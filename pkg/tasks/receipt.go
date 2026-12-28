package tasks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type Receipt struct {
	EventID  string `json:"event_id"`
	Input    string `json:"input_entry"`
	Response string `json:"response_entry"`
}

func CompletionEventID(id string) string { return id + ":terminal" }

// Acknowledge records the first successful delivery. Callers hold the session
// turn lock, and supply references to the durable input and model response.
func (r *Registry) Acknowledge(id, input, response string) error {
	if !validID(id) || input == "" || response == "" {
		return fmt.Errorf("invalid task completion receipt")
	}
	dir := filepath.Join(r.root, id)
	var receipt Receipt
	if err := readJSON(dir, "receipt.json", &receipt); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	receipt = Receipt{EventID: CompletionEventID(id), Input: input, Response: response}
	if err := writeJSON(dir, "receipt.json", receipt); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
