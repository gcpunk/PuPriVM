package verify

import (
	"axe-cr/core/rustcli"
)

// RsSp1only 使用编译产物和执行产物验证一次 SP1-only 函数执行。
func RsSp1only(compileDir, executionDir, functionName string) error {
	return rustcli.RunStatus(
		rustcli.VerifySP1OnlyCommand,
		"--compile-dir", compileDir,
		"--execution-dir", executionDir,
		"--function-name", functionName,
	)
}
