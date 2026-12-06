package verify

import (
	"axe-cr/core/rustcli"
)

func RsSp1only(compileDir, executionDir, functionName string) error {
	return rustcli.RunStatus(
		rustcli.VerifySP1OnlyCommand,
		"--compile-dir", compileDir,
		"--execution-dir", executionDir,
		"--function-name", functionName,
	)
}
