package main

import (
	"fmt"
	"os"
	"syscall"

	"github.com/tiancaiamao/ai/subcommand/run"
)

func backendPath(executable string) (string, error) {
	return run.ResolveBackend(executable)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "run6" {
		os.Args = append(os.Args[:1], os.Args[2:]...)
		run.Run6Subcommand("")
		return
	}
	executable, err := os.Executable()
	if err == nil {
		executable, err = backendPath(executable)
	}
	if err == nil {
		err = syscall.Exec(executable, append([]string{executable}, os.Args[1:]...), os.Environ())
	}
	fmt.Fprintf(os.Stderr, "ai: %v\n", err)
	os.Exit(1)
}
