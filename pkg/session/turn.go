package session

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"syscall"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
)

// LockTurn excludes live turns and recovery in both runtimes. Callers must
// release the lock after the protected operation. The stable lock file must
// not be removed while another process could have it open.
func (s *Session) LockTurn() (func(), error) {
	if !s.persist || s.sessionDir == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(s.sessionDir, 0700); err != nil {
		return nil, fmt.Errorf("prepare session turn lock: %w", err)
	}
	f, err := os.OpenFile(s.filePath()+".turn.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open session turn lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("session is busy: %w", err)
		}
		return nil, fmt.Errorf("acquire session turn lock: %w", err)
	}
	return sync.OnceFunc(func() { _ = f.Close() }), nil
}

// BeginTurn acquires the session and repairs the previous turn before allowing
// any new prompt or tool execution. A nil history means the caller's context
// has not changed on disk; a non-nil history replaces it.
func (s *Session) BeginTurn() ([]agentctx.AgentMessage, func(), error) {
	release, err := s.LockTurn()
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	changed, err := s.refreshTurnLocked()
	if err == nil {
		before := len(s.entries)
		err = s.recoverToolBatchLocked()
		changed = changed || len(s.entries) != before
	}
	var history []agentctx.AgentMessage
	if changed && err == nil {
		history = append([]agentctx.AgentMessage{}, buildSessionContext(s.entries, s.leafID, s.byID, s.sessionDir)...)
	}
	s.mu.Unlock()
	if err != nil {
		release()
		return nil, nil, err
	}
	return history, release, nil
}

func (s *Session) refreshTurnLocked() (bool, error) {
	if !s.persist || s.sessionDir == "" {
		return false, nil
	}
	fresh, err := LoadSession(s.sessionDir)
	if err != nil {
		return false, fmt.Errorf("reload session WAL: %w", err)
	}
	if tailEntryID(s.entries) == tailEntryID(fresh.entries) {
		// Preserve a local rewind when no other owner advanced the WAL.
		return false, nil
	}
	s.entries, s.byID, s.leafID = fresh.entries, fresh.byID, fresh.leafID
	s.header, s.flushed, s.fullyLoaded = fresh.header, fresh.flushed, fresh.fullyLoaded
	return true, nil
}

func tailEntryID(entries []*SessionEntry) string {
	if len(entries) == 0 {
		return ""
	}
	return entries[len(entries)-1].ID
}
