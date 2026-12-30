package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunDir(t *testing.T) {
	// With explicit baseDir
	dir := RunDir("/tmp/.ai", "abc123")
	assert.Equal(t, "/tmp/.ai/runs/abc123", dir)

	// With empty baseDir (should use home)
	home, _ := os.UserHomeDir()
	dir = RunDir("", "abc123")
	assert.Equal(t, filepath.Join(home, ".ai", "runs", "abc123"), dir)
}

func TestRunMetaPath(t *testing.T) {
	p := RunMetaPath("/tmp/.ai", "abc123")
	assert.Equal(t, "/tmp/.ai/runs/abc123/run.json", p)
}

func TestSocketPath(t *testing.T) {
	p := SocketPath("/tmp/.ai", "abc123")
	assert.Equal(t, "/tmp/.ai/runs/abc123/control.sock", p)
}

func TestConstants(t *testing.T) {
	assert.Equal(t, "running", StatusRunning)
	assert.Equal(t, "done", StatusDone)
	assert.Equal(t, "failed", StatusFailed)
	assert.Equal(t, "killed", StatusKilled)
}

func TestLoadRunMeta_FileNotFound(t *testing.T) {
	_, err := LoadRunMeta("/nonexistent/path/run.json")
	assert.Error(t, err)
}

func TestLoadRunMeta_InvalidJSON(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "bad.json")
	err := os.WriteFile(path, []byte("not json"), 0o644)
	require.NoError(t, err)
	_, err = LoadRunMeta(path)
	assert.Error(t, err)
}

func TestLoadRunMeta_SessionField(t *testing.T) {
	// The Session field must deserialize; a run.json written before it
	// existed must load without error, leaving Session empty.
	tmpDir := t.TempDir()
	path := RunMetaPath(tmpDir, "abc123")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))

	current := `{"id":"abc123","pid":1,"cwd":"/tmp","status":"done","started_at":100,"session":"0197a3f2-8b4c-7def-9a2b-3c4d5e6f7a8b"}`
	require.NoError(t, os.WriteFile(path, []byte(current), 0o644))
	loaded, err := LoadRunMeta(path)
	require.NoError(t, err)
	assert.Equal(t, "0197a3f2-8b4c-7def-9a2b-3c4d5e6f7a8b", loaded.Session, "Session should deserialize")

	legacy := `{"id":"abc123","pid":1,"cwd":"/tmp","status":"done","started_at":100}`
	require.NoError(t, os.WriteFile(path, []byte(legacy), 0o644))
	loaded, err = LoadRunMeta(path)
	require.NoError(t, err)
	assert.Equal(t, "abc123", loaded.ID)
	assert.Empty(t, loaded.Session, "legacy run.json should yield empty Session")
}
