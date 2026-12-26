//go:build managed_bash_dogfood

package main

import (
	"os"

	"github.com/tiancaiamao/ai/pkg/tasks"
)

func init() {
	if handled, code := tasks.RunWorker(os.Args[1:]); handled {
		os.Exit(code)
	}
}
