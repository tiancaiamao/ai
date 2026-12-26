//go:build managed_bash_dogfood

package app

import (
	"fmt"
	"os"

	"github.com/tiancaiamao/ai/pkg/tools"
)

func newSessionBashTool(ws *tools.Workspace, env *tools.EnvInjector) (*tools.BashTool, error) {
	bin, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("locate managed bash executable: %w", err)
	}
	return tools.NewManagedBashTool(ws, env, bin), nil
}
