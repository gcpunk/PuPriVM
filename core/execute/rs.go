package execute

import (
	"axe-cr/core/rustcli"
	"path/filepath"
)

type RsSp1Result struct {
	PvPath   string
	RpPath   string
	PfPath   string
	VkeyPath string
}

func RsSp1only(compileDir, functionName, inputPath, mode, workDir string) (RsSp1Result, error) {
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

	basePath := filepath.Join(workDir, "execution_out")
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
