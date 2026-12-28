// Command ai6-tui is the interactive TUI frontend for the ai6 backend.
// It is a pure ACP client: the serve lifecycle (start, stop, log capture)
// belongs to the airun launcher script, which passes the run id and the
// control socket.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/tiancaiamao/ai/subcommand/run"
	"github.com/tiancaiamao/ai/subcommand/run/tui"
)

func main() {
	fs := flag.NewFlagSet("ai6-tui", flag.ExitOnError)
	idFlag := fs.String("id", "", "ai6 run id (required)")
	socketFlag := fs.String("socket", "", "ACP control socket (default: ~/.ai/runs/<id>/control.sock)")
	inputFlag := fs.String("input", "", "Initial prompt to send after startup")
	inputFileFlag := fs.String("input-file", "", "Read initial prompt from file")
	_ = fs.Parse(os.Args[1:])

	runID := strings.TrimSpace(*idFlag)
	if runID == "" {
		fmt.Fprint(os.Stderr, "ai6-tui: --id is required\n\nUsage:\n  ai6-tui --id <run-id> [--socket <path>] [--input <text>] [--input-file <path>]\n")
		os.Exit(2)
	}
	socket := strings.TrimSpace(*socketFlag)
	if socket == "" {
		socket = tui.SocketPath("", runID)
	}
	inputText := *inputFlag
	if *inputFileFlag != "" {
		data, err := os.ReadFile(*inputFileFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: failed to read input file: %v\n", err)
			os.Exit(1)
		}
		inputText = string(data)
	}
	os.Exit(run.AttachTUI(runID, socket, inputText))
}