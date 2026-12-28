package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestReserveTaskDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "task with spaces")
	var results [2]error
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = reserveTaskDir(dir)
		}()
	}
	wg.Wait()
	if (results[0] == nil) == (results[1] == nil) {
		t.Fatalf("only one reservation may succeed: %v", results)
	}
	st, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !st.IsDir() || st.Mode().Perm() != 0700 {
		t.Fatalf("reservation mode: %v", st.Mode())
	}
	if err := reserveTaskDir(filepath.Join(dir, "missing", "task")); err == nil {
		t.Fatal("reservation created a missing parent")
	}
}

func TestLaunchPermitRevokedBeforeLateClaim(t *testing.T) {
	dir := newPermitFixture(t)
	if err := revokeLaunch(dir); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := claimLaunch(dir); err == nil {
		t.Fatal("late launcher acquired a revoked permit")
	}
	assertPermitOutcome(t, dir, "revoked")
}

func TestLaunchPermitClaimRacesRecovery(t *testing.T) {
	for range 32 {
		dir := newPermitFixture(t)
		start := make(chan struct{})
		var claimErr, revokeErr error
		var done sync.WaitGroup
		done.Add(2)
		go func() {
			defer done.Done()
			<-start
			claimErr = claimLaunch(dir)
		}()
		go func() {
			defer done.Done()
			<-start
			revokeErr = revokeLaunch(dir)
		}()
		close(start)
		done.Wait()
		if (claimErr == nil) == (revokeErr == nil) {
			t.Fatalf("expected exactly one winner: claim=%v revoke=%v", claimErr, revokeErr)
		}
		winner := "claimed"
		if revokeErr == nil {
			winner = "revoked"
		}
		assertPermitOutcome(t, dir, winner)
	}
}

func TestRecoverUnusedLaunch(t *testing.T) {
	var unused []string
	for range 10 {
		unused = append(unused, newPermitFixture(t))
	}
	claimed := newPermitFixture(t)
	if err := claimLaunch(claimed); err != nil {
		t.Fatal(err)
	}
	missing := t.TempDir()
	conflicting := newPermitFixture(t)
	if err := os.WriteFile(filepath.Join(conflicting, "revoked"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		for _, dir := range unused {
			releasable, err := recoverUnusedLaunch(dir)
			if err != nil || !releasable {
				t.Fatalf("recover unused %s: releasable=%v, err=%v", dir, releasable, err)
			}
			if err := claimLaunch(dir); err == nil {
				t.Fatalf("late launcher acquired revoked permit in %s", dir)
			}
		}
		for _, dir := range []string{claimed, missing, conflicting} {
			releasable, err := recoverUnusedLaunch(dir)
			if err != nil || releasable {
				t.Fatalf("recover ambiguous %s: releasable=%v, err=%v", dir, releasable, err)
			}
		}
	}
	if releasable, err := recoverUnusedLaunch(filepath.Join(missing, "absent")); err == nil || releasable {
		t.Fatalf("recover unreadable directory: releasable=%v, err=%v", releasable, err)
	}
}

func TestStartRecoversUnusedReservationsBeforeCapacityCheck(t *testing.T) {
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(root, exe)
	if err := os.Mkdir(r.root, 0700); err != nil {
		t.Fatal(err)
	}
	var pending []string
	for i := range maxActive {
		dir := filepath.Join(r.root, strings.Repeat(string(rune('0'+i)), 32))
		if err := reserveTaskDir(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "launch"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		pending = append(pending, dir)
	}
	id, err := r.Start(Command{Source: "exit 0"})
	if err != nil {
		t.Fatal(err)
	}
	until(t, func() bool {
		result, err := r.Snapshot(id)
		return err == nil && result.terminal()
	})
	for _, dir := range pending {
		assertPermitOutcome(t, dir, "revoked")
		if err := claimLaunch(dir); err == nil {
			t.Fatalf("late launcher acquired %s", dir)
		}
	}
	// With ten claimed, unconfirmed tasks, refuse before spawning anything.
	for _, dir := range pending {
		if err := os.Rename(filepath.Join(dir, "revoked"), filepath.Join(dir, "claimed")); err != nil {
			t.Fatal(err)
		}
	}
	r = NewRegistry(root, "/invalid/executable")
	if id, err := r.Start(Command{Source: "exit 0"}); err == nil || id != "" || !strings.Contains(err.Error(), "capacity") {
		t.Fatalf("start at capacity = %q, %v", id, err)
	}
}

func TestStartFailureRevokesUnclaimedPermit(t *testing.T) {
	for _, tc := range []struct {
		name string
		exe  string
	}{
		{"missing executable", filepath.Join(t.TempDir(), "missing-worker")},
		// The shell rejects the private worker flag and exits without claiming.
		{"worker exits before claim", "/bin/sh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRegistry(t.TempDir(), tc.exe)
			id, err := r.Start(Command{CallID: "call", Source: "exit 0"})
			if err == nil || id == "" {
				t.Fatalf("start failure: id=%q, err=%v", id, err)
			}
			row, err := r.FindByCallID("call")
			if err != nil || row.ID != id || row.Status != StartFailed || row.Reason == "" {
				t.Fatalf("recorded failure: %+v, %v", row, err)
			}
			dir := filepath.Join(r.root, id)
			if revoked, err := marker(dir, "revoked"); err != nil || !revoked {
				t.Fatalf("revocation marker: present=%v, err=%v", revoked, err)
			}
			if err := claimLaunch(dir); err == nil {
				t.Fatal("late worker acquired revoked permit")
			}
		})
	}
}

func newPermitFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "launch"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func assertPermitOutcome(t *testing.T, dir, want string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != want {
		t.Fatalf("permit files = %v, want only %q", entries, want)
	}
}
