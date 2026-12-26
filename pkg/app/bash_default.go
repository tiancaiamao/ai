//go:build !managed_bash_dogfood

package app

import "github.com/tiancaiamao/ai/pkg/tools"

func registerSessionBashTools(registry *tools.Registry, ws *tools.Workspace, env *tools.EnvInjector) error {
	registry.Register(tools.NewBashToolWithEnv(ws, env))
	return nil
}
