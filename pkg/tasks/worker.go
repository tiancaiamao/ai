package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	guardianFlag = "--internal-task-group"
	tailLimit    = 64 << 10
	closeGrace   = 100 * time.Millisecond
)

// RunWorker dispatches the private, per-invocation entry points. The worker
// owns result publication and output, the group leader owns all signalling.
func RunWorker(args []string) (bool, int) {
	if len(args) == 0 || (args[0] != workerFlag && args[0] != guardianFlag) {
		return false, 0
	}
	if len(args) != 3 || !filepath.IsAbs(args[1]) {
		return true, 2
	}
	var err error
	if args[0] == workerFlag {
		err = runWorker(args[1], args[2])
	} else {
		err = runGroup(args[1], args[2])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return true, 1
	}
	return true, 0
}

func runWorker(dir, source string) error {
	owner, err := lockFile(filepath.Join(dir, "owner.lock"), true)
	if err != nil {
		return err
	}
	defer owner.Close()
	var meta intent
	if err := readJSON(dir, "meta.json", &meta); err != nil {
		return err
	}
	if err := claimLaunch(dir); err != nil {
		return err
	}
	startFailed := func(err error) error {
		return putResult(dir, Result{Status: StartFailed, Reason: err.Error()})
	}
	if err := atomicWrite(dir, "output.log", nil, false); err != nil {
		return startFailed(err)
	}
	bin, err := os.Executable()
	if err != nil {
		return startFailed(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		return startFailed(err)
	}
	defer outR.Close()
	defer outW.Close()
	stateR, stateW, err := os.Pipe()
	if err != nil {
		return startFailed(err)
	}
	defer stateR.Close()
	defer stateW.Close()
	group := exec.Command(bin, guardianFlag, dir, source)
	group.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	group.Stdin, group.Stdout, group.Stderr = os.Stdin, outW, outW
	group.ExtraFiles = []*os.File{stateW}
	if err := group.Start(); err != nil {
		return startFailed(err)
	}
	outW.Close()
	stateW.Close()
	done := make(chan error, 1)
	go func() { done <- group.Wait() }()
	tail := &tailBuffer{}
	drained := make(chan error, 1)
	go func() { _, err := io.Copy(tail, outR); drained <- err }()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	var waitErr, errorLog error
	live := true
	for live {
		select {
		case waitErr = <-done:
			live = false
		case <-tick.C:
			if errorLog == nil {
				errorLog = atomicWrite(dir, "output.log", tail.snapshot(), false)
			}
		}
	}
	// Descendants that deliberately detached may still hold stdout open.
	timer := time.NewTimer(closeGrace)
	defer timer.Stop()
	select {
	case err := <-drained:
		errorLog = errors.Join(errorLog, err)
	case <-timer.C:
		outR.Close()
		<-drained
	}
	errorLog = errors.Join(errorLog, atomicWrite(dir, "output.log", tail.snapshot(), false))
	var result Result
	var exit *exec.ExitError
	if !errors.As(waitErr, &exit) {
		return errors.Join(errorLog, errors.New("guardian did not confirm group closure"))
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		return errors.Join(errorLog, errors.New("guardian did not confirm group closure"))
	}
	if err := json.NewDecoder(io.LimitReader(stateR, 4096)).Decode(&result); err != nil {
		return errors.Join(errorLog, err)
	}
	// The self-directed group KILL has been delivered. Verify the group has
	// disappeared; a lingering group is not a confirmed terminal result.
	deadline := time.Now().Add(time.Second)
	for {
		err := syscall.Kill(-group.Process.Pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			break
		}
		if err != nil || time.Now().After(deadline) {
			return errors.Join(errorLog, fmt.Errorf("could not verify process group closure: %v", err))
		}
		time.Sleep(pollEvery)
	}
	if errorLog != nil {
		result.Reason = strings.TrimSpace(result.Reason + "; output: " + errorLog.Error())
	}
	return putResult(dir, result)
}

func runGroup(dir, source string) error {
	if syscall.Getpgrp() != os.Getpid() {
		return errors.New("guardian is not its group leader")
	}
	state := os.NewFile(3, "task-result")
	defer state.Close()
	syscall.CloseOnExec(3)
	var meta intent
	if err := readJSON(dir, "meta.json", &meta); err != nil {
		return err
	}
	// Catch only in the guardian: caught handlers reset on exec so the shell
	// receives TERM normally. The guardian keeps the group identity until KILL.
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	defer signal.Stop(term)
	var result Result
	if result, err := stopReason(dir, meta); err != nil || result.Status != "" {
		return closeGroup(state, result, err)
	}
	cmd := exec.Command("/bin/sh", "-c", source)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return closeGroup(state, Result{Status: StartFailed, Reason: err.Error()}, nil)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			result = shellResult(err)
			return closeGroup(state, result, nil)
		case <-tick.C:
			// Prefer a completed shell over a cancellation on the same tick.
			select {
			case err := <-done:
				return closeGroup(state, shellResult(err), nil)
			default:
			}
			if result, err := stopReason(dir, meta); err != nil || result.Status != "" {
				return closeGroup(state, result, err)
			}
		}
	}
}

func stopReason(dir string, meta intent) (Result, error) {
	if meta.Deadline != nil && !time.Now().Before(*meta.Deadline) {
		return Result{Status: TimedOut}, nil
	}
	cancel, err := marker(dir, "cancel")
	if err != nil {
		return Result{}, err
	}
	if cancel {
		return Result{Status: Cancelled}, nil
	}
	return Result{}, nil
}

func shellResult(err error) Result {
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return Result{Status: Unknown, Reason: err.Error()}
		}
		code = exit.ExitCode()
		if code < 0 {
			return Result{Status: Exited, Reason: exit.Error()}
		}
	}
	return Result{Status: Exited, ExitCode: &code}
}

func closeGroup(state *os.File, result Result, cause error) error {
	if cause != nil {
		result = Result{Status: Unknown, Reason: cause.Error()}
	}
	if err := syscall.Kill(0, syscall.SIGTERM); err != nil {
		return err
	}
	time.Sleep(closeGrace)
	// Publish over a private descriptor. The worker commits the terminal fact
	// only after this group leader has exited and closure has been verified.
	err := json.NewEncoder(state).Encode(result)
	return errors.Join(err, syscall.Kill(0, syscall.SIGKILL))
}

type tailBuffer struct {
	mu   sync.Mutex
	data []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) >= tailLimit {
		b.data = append(b.data[:0], p[len(p)-tailLimit:]...)
	} else {
		if excess := len(b.data) + len(p) - tailLimit; excess > 0 {
			b.data = b.data[:copy(b.data, b.data[excess:])]
		}
		b.data = append(b.data, p...)
	}
	return len(p), nil
}

func (b *tailBuffer) snapshot() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.data
	for len(p) > 0 && !utf8.RuneStart(p[0]) {
		p = p[1:]
	}
	return []byte(strings.ToValidUTF8(string(p), "\uFFFD"))
}
