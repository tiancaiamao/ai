package tasks

import (
	"errors"
	"os"
)

const PageSize = 20

// Page returns a lexicographically ordered session snapshot. The cursor is
// exclusive, so removing a record between pages doesn't invalidate it.
func (r *Registry) Page(after string) ([]Result, string, error) {
	if after != "" && !validID(after) {
		return nil, "", errors.New("invalid task cursor")
	}
	entries, err := os.ReadDir(r.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	var results []Result
	for _, entry := range entries {
		id := entry.Name()
		if id <= after || !entry.IsDir() || !validID(id) {
			continue
		}
		if len(results) == PageSize {
			return results, results[len(results)-1].ID, nil
		}
		result, err := r.Snapshot(id)
		if errors.Is(err, os.ErrNotExist) {
			continue // A record can be reclaimed during enumeration.
		}
		if err != nil {
			return nil, "", err
		}
		results = append(results, result)
	}
	return results, "", nil
}
