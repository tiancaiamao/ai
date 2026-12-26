//go:build !managed_bash_dogfood

package app

import "github.com/tiancaiamao/ai/pkg/tools"

const managedBashDogfood = false

func registerSessionBashTools(registry *tools.Registry, ws *tools.Workspace, env *tools.EnvInjector, _ bool) error {
	registry.Register(tools.NewBashToolWithEnv(ws, env))
	return nil
}
