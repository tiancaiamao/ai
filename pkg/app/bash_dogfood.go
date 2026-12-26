//go:build managed_bash_dogfood

package app

import (
	"fmt"
	"os"
	"time"

	"github.com/tiancaiamao/ai/pkg/tools"
)

const managedBashDogfood = true

// HandlePromptTurn is available only when correlated managed turns are enabled.
func (app *App) HandlePromptTurn(message string, raw bool, _ string, id string) (any, error) {
	return app.handleManagedPrompt(message, raw, id)
}

func registerSessionBashTools(registry *tools.Registry, ws *tools.Workspace, env *tools.EnvInjector, handoff bool) error {
	bin, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate managed bash executable: %w", err)
	}
	bash := tools.NewManagedBashTool(ws, env, bin)
	if handoff {
		bash.SetForegroundBudget(120 * time.Second)
	}
	registry.Register(bash)
	registry.Register(tools.NewTaskWaitTool())
	registry.Register(tools.NewTaskKillTool())
	return nil
}
