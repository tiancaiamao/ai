package tasks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	maxActive  = 10
	maxLimit   = 4 * time.Hour
	pollEvery  = 25 * time.Millisecond
	workerFlag = "--internal-task-worker"
)

type Status string

const (
	Running     Status = "running"
	Cancelling  Status = "cancelling"
	Exited      Status = "exited"
	TimedOut    Status = "timed_out"
	Cancelled   Status = "cancelled"
	StartFailed Status = "start_failed"
	Unknown     Status = "unknown"
)

type Result struct {
	ID         string     `json:"-"`
	CallID     string     `json:"-"`
	LaunchedAt time.Time  `json:"-"`
	Deadline   *time.Time `json:"-"`
	Status     Status     `json:"status"`
	ExitCode   *int       `json:"exit_code,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	FinishedAt time.Time  `json:"finished_at,omitempty"`
	Tail       string     `json:"-"`
}

func (r Result) terminal() bool {
	return r.Status == Exited || r.Status == TimedOut || r.Status == Cancelled || r.Status == StartFailed
}

type Command struct {
	Source, Dir string
	CallID      string
	Env         []string
	Stdin       *os.File

	Limit time.Duration // Zero means no execution deadline.
}

type Registry struct{ root, executable string }

// NewRegistry opens the task store rooted in one persisted session. The
// executable must dispatch RunWorker before parsing its ordinary CLI flags.
func NewRegistry(sessionDir, executable string) *Registry {
	return &Registry{root: filepath.Join(sessionDir, "tasks"), executable: executable}
}

type intent struct {
	CallID     string     `json:"call_id,omitempty"`
	LaunchedAt time.Time  `json:"launched_at,omitempty"`
	Deadline   *time.Time `json:"deadline,omitempty"`
}

// Start reserves storage before invoking the worker. On ambiguous start, the
// returned ID can be queried; callers must not retry the command on error.
func (r *Registry) Start(c Command) (string, error) {
	if c.Limit < 0 || c.Limit > maxLimit || c.Source == "" {
		return "", errors.New("invalid task command or execution limit")
	}
	if !filepath.IsAbs(r.root) || !filepath.IsAbs(r.executable) {
		return "", errors.New("task store and executable must use absolute paths")
	}
	if err := os.Mkdir(r.root, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	lock, err := lockFile(filepath.Join(r.root, ".registry.lock"), false)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	entries, err := os.ReadDir(r.root)
	if err != nil {
		return "", err
	}
	var active []string
	for _, entry := range entries {
		if entry.Name() == ".registry.lock" {
			continue
		}
		if !entry.IsDir() || !validID(entry.Name()) {
			return "", fmt.Errorf("invalid task store entry: %s", entry.Name())
		}
		dir := filepath.Join(r.root, entry.Name())
		result, err := readResult(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if result.terminal() {
			continue
		}
		unused, err := recoverUnusedLaunch(dir)
		if err != nil {
			return "", err
		}
		if !unused {
			active = append(active, entry.Name())
		}
	}
	if len(active) >= maxActive {
		return "", fmt.Errorf("task capacity %d reached; inspect or cancel: %s", maxActive, strings.Join(active, ", "))
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(token[:])
	dir := filepath.Join(r.root, id)
	if err := reserveTaskDir(dir); err != nil {
		return "", err
	}
	failed := func(err error) (string, error) {
		return id, errors.Join(err, putResult(dir, Result{Status: StartFailed, Reason: err.Error()}))
	}
	meta := intent{CallID: c.CallID, LaunchedAt: time.Now()}
	if c.Limit > 0 {
		deadline := meta.LaunchedAt.Add(c.Limit)
		meta.Deadline = &deadline
	}
	if err := writeJSON(dir, "meta.json", meta); err != nil {
		return failed(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "launch"), nil, 0600); err != nil {
		return failed(err)
	}
	child := exec.Command(r.executable, workerFlag, dir, c.Source)
	child.Dir, child.Env = c.Dir, c.Env
	if c.Stdin != nil {
		child.Stdin = c.Stdin
	}
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := child.Start(); err != nil {
		if revokeErr := revokeLaunch(dir); revokeErr != nil {
			return id, errors.Join(err, revokeErr)
		}
		return failed(err)
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	// Keep other registries from revoking this permit during normal startup.
	// If the entire launcher dies, recovery can revoke it immediately.
	startup := time.NewTimer(3 * time.Second)
	defer startup.Stop()
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		switch exists, err := marker(dir, "claimed"); {
		case err != nil:
			return id, err
		case exists:
			return id, nil
		}
		select {
		case err := <-done:
			if claimed, checkErr := marker(dir, "claimed"); checkErr != nil || claimed {
				return id, checkErr
			}
			if err == nil {
				err = errors.New("worker exited before confirming launch")
			}
			if revokeErr := revokeLaunch(dir); revokeErr == nil {
				return failed(err)
			}
			return id, err
		case <-startup.C:
			if claimed, checkErr := marker(dir, "claimed"); checkErr != nil || claimed {
				return id, checkErr
			}
			err := errors.New("worker launch not confirmed before startup deadline")
			if revokeErr := revokeLaunch(dir); revokeErr == nil {
				return failed(err)
			}
			return id, err
		case <-tick.C:
		}
	}
}

// Snapshot queries a task using only its session's records.
func (r *Registry) Snapshot(id string) (Result, error) {
	result, err := r.snapshotState(id)
	if err != nil {
		return Result{}, err
	}
	tail, err := os.ReadFile(filepath.Join(r.root, id, "output.log"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Result{}, err
	}
	result.Tail = string(tail)
	return result, nil
}

func (r *Registry) snapshotState(id string) (Result, error) {
	if !validID(id) {
		return Result{}, os.ErrNotExist
	}
	dir := filepath.Join(r.root, id)
	if _, err := os.Stat(dir); err != nil {
		return Result{}, err
	}
	result, err := readResult(dir)
	if errors.Is(err, os.ErrNotExist) {
		result, err = inspectOwner(dir)
	}
	if err != nil {
		return Result{}, err
	}
	result.ID = id
	if err := attachIntent(dir, &result); err != nil {
		return Result{}, err
	}
	return result, nil
}

// Cancel asks the live worker to close its group. It never signals an identity
// from disk, and leaving or cancelling a Wait does not call it.
func (r *Registry) Cancel(id string) (Result, error) {
	result, err := r.Snapshot(id)
	if err != nil || result.terminal() {
		return result, err
	}
	dir := filepath.Join(r.root, id)
	lock, err := lockFile(filepath.Join(dir, "route.lock"), false)
	if err != nil {
		return Result{}, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "cancel"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		err = f.Close()
	}
	if closeErr := lock.Close(); closeErr != nil {
		return Result{}, closeErr
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		return Result{}, err
	}
	return r.Snapshot(id)
}

// Wait returns the ready results from the requested IDs once any one is ready.
// Unknown is returned for inspection, but never releases registry capacity.
func (r *Registry) Wait(ctx context.Context, ids []string) ([]Result, error) {
	results, _, err := r.WaitWithDuration(ctx, ids)
	return results, err
}

// WaitWithDuration also reports time spent awaiting changes, excluding reads.
func (r *Registry) WaitWithDuration(ctx context.Context, ids []string) ([]Result, time.Duration, error) {
	if len(ids) == 0 {
		return nil, 0, errors.New("wait needs at least one task ID")
	}
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	var waited time.Duration
	for {
		var ready []Result
		for _, id := range ids {
			result, err := r.Snapshot(id)
			if err != nil {
				return nil, waited, err
			}
			if result.terminal() || result.Status == Unknown {
				ready = append(ready, result)
			}
		}
		if len(ready) > 0 {
			return ready, waited, nil
		}
		start := time.Now()
		select {
		case <-ctx.Done():
			return nil, waited + time.Since(start), ctx.Err()
		case <-tick.C:
			waited += time.Since(start)
		}
	}
}

func inspectOwner(dir string) (Result, error) {
	revoked, err := marker(dir, "revoked")
	if err != nil {
		return Result{}, err
	}
	if revoked {
		return Result{Status: StartFailed, Reason: "launch permit revoked"}, nil
	}
	owner, err := lockFile(filepath.Join(dir, "owner.lock"), true)
	if err != nil && !errors.Is(err, syscall.EWOULDBLOCK) {
		return Result{}, err
	}
	if owner != nil {
		defer owner.Close()
		// The worker may have committed its result just before releasing the lock.
		if result, err := readResult(dir); !errors.Is(err, os.ErrNotExist) {
			return result, err
		}
		return Result{Status: Unknown, Reason: "no live worker and no recorded result"}, nil
	}
	cancelling, err := marker(dir, "cancel")
	if err != nil {
		return Result{}, err
	}
	if cancelling {
		return Result{Status: Cancelling}, nil
	}
	return Result{Status: Running}, nil
}

func validID(id string) bool {
	b, err := hex.DecodeString(id)
	return len(b) == 16 && err == nil && strings.ToLower(id) == id
}

func lockFile(path string, nonblock bool) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	op := syscall.LOCK_EX
	if nonblock {
		op |= syscall.LOCK_NB
	}
	for {
		err = syscall.Flock(int(f.Fd()), op)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func marker(dir, name string) (bool, error) {
	_, err := os.Stat(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func readResult(dir string) (Result, error) {
	var result Result
	err := readJSON(dir, "result.json", &result)
	if err == nil && !result.terminal() && result.Status != Unknown {
		err = fmt.Errorf("invalid stored task status %q", result.Status)
	}
	return result, err
}

func putResult(dir string, result Result) error {
	lock, err := lockFile(filepath.Join(dir, "route.lock"), false)
	if err != nil {
		return err
	}
	defer lock.Close()
	result.FinishedAt = time.Now()
	return writeJSON(dir, "result.json", result)
}

func readJSON(dir, name string, v any) error {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeJSON(dir, name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return atomicWrite(dir, name, b, true)
}

func atomicWrite(dir, name string, b []byte, sync bool) error {
	f, err := os.CreateTemp(dir, "."+name+"-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil && sync {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
