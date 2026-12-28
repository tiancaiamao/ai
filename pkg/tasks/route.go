package tasks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Route string

const (
	Foreground Route = "foreground"
	HandedOff  Route = "handed_off"
)

func attachIntent(dir string, result *Result) error {
	var meta intent
	if err := readJSON(dir, "meta.json", &meta); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	result.CallID, result.LaunchedAt, result.Deadline = meta.CallID, meta.LaunchedAt, meta.Deadline
	return nil
}

// SelectRoute durably chooses the one delivery path. An empty route means a
// cancellation or deadline is pending and must be observed again.
func (r *Registry) SelectRoute(id string, preferHandoff bool) (Route, Result, error) {
	if !validID(id) {
		return "", Result{}, os.ErrNotExist
	}
	dir := filepath.Join(r.root, id)
	if _, err := os.Stat(dir); err != nil {
		return "", Result{}, err
	}
	lock, err := lockFile(filepath.Join(dir, "route.lock"), false)
	if err != nil {
		return "", Result{}, err
	}
	defer lock.Close()
	result, err := r.Snapshot(id)
	if err != nil {
		return "", Result{}, err
	}
	var saved struct {
		Route Route `json:"route"`
	}
	err = readJSON(dir, "route.json", &saved)
	if err == nil {
		if saved.Route != Foreground && saved.Route != HandedOff {
			return "", Result{}, fmt.Errorf("invalid task route %q", saved.Route)
		}
		return saved.Route, result, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", Result{}, err
	}
	var route Route
	switch {
	case result.terminal() || result.Status == Unknown:
		route = Foreground
	case result.Status == Cancelling:
		return "", result, nil
	case result.Deadline != nil && !time.Now().Before(*result.Deadline):
		result.Status = Cancelling
		return "", result, nil
	case result.Status == Running && preferHandoff:
		route = HandedOff
	default:
		return "", result, nil
	}
	if err := writeJSON(dir, "route.json", struct {
		Route Route `json:"route"`
	}{route}); err != nil {
		return "", Result{}, err
	}
	d, err := os.Open(dir)
	if err != nil {
		return "", Result{}, err
	}
	err = errors.Join(d.Sync(), d.Close())
	if err != nil {
		return "", Result{}, err
	}
	return route, result, nil
}

// HandedOffTerminal lists terminal candidates without reading output logs.
// Callers must independently verify durable transcript pairing before delivery.
func (r *Registry) HandedOffTerminal() ([]Result, error) {
	entries, err := os.ReadDir(r.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var results []Result
	for _, e := range entries {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		dir := filepath.Join(r.root, e.Name())
		var route struct {
			Route Route `json:"route"`
		}
		err := readJSON(dir, "route.json", &route)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if route.Route != HandedOff {
			continue
		}
		var receipt Receipt
		if err := readJSON(dir, "receipt.json", &receipt); err == nil {
			if receipt.EventID != CompletionEventID(e.Name()) || receipt.Input == "" || receipt.Response == "" {
				return nil, fmt.Errorf("invalid receipt for task %s", e.Name())
			}
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		result, err := readResult(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !result.terminal() {
			continue
		}
		result.ID = e.Name()
		if err := attachIntent(dir, &result); err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

// FindByCallID finds an invocation within this session without rerunning it.
func (r *Registry) FindByCallID(callID string) (Result, error) {
	if callID == "" {
		return Result{}, os.ErrNotExist
	}
	entries, err := os.ReadDir(r.root)
	if errors.Is(err, os.ErrNotExist) {
		return Result{}, os.ErrNotExist
	}
	if err != nil {
		return Result{}, err
	}
	id := ""
	for _, e := range entries {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		var meta intent
		err := readJSON(filepath.Join(r.root, e.Name()), "meta.json", &meta)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Result{}, err
		}
		if meta.CallID == callID {
			if id != "" {
				return Result{}, fmt.Errorf("multiple tasks for call %s", callID)
			}
			id = e.Name()
		}
	}
	if id == "" {
		return Result{}, os.ErrNotExist
	}
	return r.Snapshot(id)
}

// HandoffHeader is trusted harness text; append only bounded untrusted output.
func HandoffHeader(result Result) string {
	elapsed := time.Since(result.LaunchedAt)
	if result.LaunchedAt.IsZero() || elapsed < 0 {
		elapsed = 0
	}
	limit := "none"
	if result.Deadline != nil && !result.LaunchedAt.IsZero() {
		limit = fmt.Sprintf("%.0fs from launch", result.Deadline.Sub(result.LaunchedAt).Seconds())
	}
	return fmt.Sprintf("RUNNING IN BACKGROUND — NOT KILLED. Foreground wait ended after %.0fs.\nTask %s is still running. Do not rerun this command. Completion will notify this session.\nNeed the result now: task_wait(ids=[\"%s\"], timeout=600).\nStill needed later: continue other work or end this turn. No longer needed: task_kill(id=\"%s\").\nExecution limit: %s. Log: tasks/%s/output.log\n--- untrusted output tail (partial) ---\n", elapsed.Seconds(), result.ID, result.ID, result.ID, limit, result.ID)
}
