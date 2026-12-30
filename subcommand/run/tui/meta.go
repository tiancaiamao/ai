package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Status constants for run lifecycle states.
const (
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusKilled  = "killed"
)

// RunMeta mirrors a single run's run.json as written by the serve side.
// The TUI only reads it (currently just Status, to derive the exit code).
type RunMeta struct {
	ID           string `json:"id"`                // 6-char hex ID
	PID          int    `json:"pid"`               // Process ID
	CWD          string `json:"cwd"`               // working directory where ai run was invoked
	Status       string `json:"status"`            // running, done, failed, killed
	StartedAt    int64  `json:"started_at"`        // unix timestamp
	FinishedAt   int64  `json:"finished_at"`       // unix timestamp, 0 if still running
	Name         string `json:"name"`              // optional human-readable name
	PidStartTime int64  `json:"pid_start_time"`    // epoch seconds of process start (for PID reuse detection)
	Session      string `json:"session,omitempty"` // session UUID this run is currently attached to
}

// RunDir returns the directory path for a run: <baseDir>/runs/<id>/.
// If baseDir is empty, it defaults to ~/.ai.
func RunDir(baseDir, id string) string {
	base := resolveBase(baseDir)
	return filepath.Join(base, "runs", id)
}

// RunMetaPath returns the path to run.json inside the run directory.
func RunMetaPath(baseDir, id string) string {
	return filepath.Join(RunDir(baseDir, id), "run.json")
}

// SocketPath returns the path to control.sock inside the run directory.
func SocketPath(baseDir, id string) string {
	return filepath.Join(RunDir(baseDir, id), "control.sock")
}

// LoadRunMeta reads and parses a single run.json file.
func LoadRunMeta(path string) (*RunMeta, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read run meta %s: %w", path, err)
	}
	var meta RunMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("parse run meta %s: %w", path, err)
	}
	return &meta, nil
}

// --- internal helpers ---

func resolveBase(baseDir string) string {
	if baseDir != "" {
		return baseDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		// fallback
		return filepath.Join("/tmp", ".ai")
	}
	return filepath.Join(home, ".ai")
}
