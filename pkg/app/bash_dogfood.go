//go:build managed_bash_dogfood

package app

import (
	"fmt"
	"os"

	"github.com/tiancaiamao/ai/pkg/tools"
)

func registerSessionBashTools(registry *tools.Registry, ws *tools.Workspace, env *tools.EnvInjector) error {
	bin, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate managed bash executable: %w", err)
	}
	registry.Register(tools.NewManagedBashTool(ws, env, bin))
	registry.Register(tools.NewTaskWaitTool())
	registry.Register(tools.NewTaskKillTool())
	return nil
}
