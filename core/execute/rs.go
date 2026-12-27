package execute

import (
	"axe-cr/core/rustcli"
	"fmt"
	"os"
	"path/filepath"
)

type RsSp1Result struct {
	PvPath   string
	RpPath   string
	PfPath   string
	VkeyPath string
}

// RsSp1only 执行一个 SP1-only 函数，并返回 execution_out 下的产物路径。
func RsSp1only(compileDir, functionName, inputPath, mode, workDir string) (RsSp1Result, error) {
	outputDir := filepath.Join(workDir, "execution_out")
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return RsSp1Result{}, fmt.Errorf("create execution output directory %q: %w", outputDir, err)
	}

	args := []string{
		"--compile-dir", compileDir,
		"--function-name", functionName,
		"--mode", mode,
		"--work-dir", workDir,
	}
	if inputPath != "" {
		args = append(args, "--input", inputPath)
	}
	if err := rustcli.RunStatus(rustcli.ExecuteSP1OnlyCommand, args...); err != nil {
		return RsSp1Result{}, err
	}

	basePath := outputDir
	pvPath := filepath.Join(basePath, "pv.txt")
	rpPath := filepath.Join(basePath, "report.json")
	pfPath := filepath.Join(basePath, "proof.bin")
	vkeyPath := filepath.Join(basePath, "vkey.txt")

	return RsSp1Result{
		PvPath:   pvPath,
		RpPath:   rpPath,
		PfPath:   pfPath,
		VkeyPath: vkeyPath,
	}, nil
}
