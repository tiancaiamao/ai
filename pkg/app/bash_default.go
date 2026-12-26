//go:build !managed_bash_dogfood

package app

import "github.com/tiancaiamao/ai/pkg/tools"

func newSessionBashTool(ws *tools.Workspace, env *tools.EnvInjector) (*tools.BashTool, error) {
	return tools.NewBashToolWithEnv(ws, env), nil
}
