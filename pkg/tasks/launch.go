package tasks

import (
	"os"
	"path/filepath"
)

func reserveTaskDir(dir string) error {
	return os.Mkdir(dir, 0700)
}

func claimLaunch(dir string) error {
	return os.Rename(filepath.Join(dir, "launch"), filepath.Join(dir, "claimed"))
}

// revokeLaunch succeeds only if recovery prevents the wrapper from claiming
// this permit. A failure is not proof that the command has started or stopped.
func revokeLaunch(dir string) error {
	return os.Rename(filepath.Join(dir, "launch"), filepath.Join(dir, "revoked"))
}

// recoverUnusedLaunch runs under exclusive registry ownership. The wrapper
// can still claim launch; only a successful rename or a lone revoked marker
// proves that a previously issued permit cannot be used.
func recoverUnusedLaunch(dir string) (bool, error) {
	type permitState struct{ launch, claimed, revoked bool }
	read := func() (permitState, error) {
		entries, err := os.ReadDir(dir)
		var state permitState
		for _, entry := range entries {
			switch entry.Name() {
			case "launch":
				state.launch = true
			case "claimed":
				state.claimed = true
			case "revoked":
				state.revoked = true
			}
		}
		return state, err
	}
	state, err := read()
	if err != nil {
		return false, err
	}
	switch state {
	case permitState{revoked: true}:
		return true, nil
	case permitState{launch: true}:
		err = revokeLaunch(dir)
		if err == nil {
			return true, nil
		}
		if state, readErr := read(); readErr == nil && state == (permitState{claimed: true}) {
			return false, nil
		}
		return false, err
	default:
		return false, nil
	}
}
