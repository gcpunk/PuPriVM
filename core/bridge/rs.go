package bridge

import (
	"axe-cr/core/execute"
	"axe-cr/core/utils"
	"axe-cr/core/verify"
	"path/filepath"
)

// CallRS serializes VM input and invokes the configured Rust/SP1 function.
func CallRS(exeDir, wkdir, funName string, ini map[int]int64, inb map[int][]byte, mode string) (*execute.RsSp1Result, error) {
	funTargetPath := filepath.Join(exeDir, "function", funName)

	inputFilePath, err := utils.SerializeSP1input(ini, inb, wkdir)
	if err != nil {
		return nil, err
	}

	res, err := execute.RsSp1only(funTargetPath, funName, inputFilePath, mode, wkdir)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

func VerifyRS(exeDir, ewkdir, funName string) error {
	funTargetPath := filepath.Join(exeDir, "function", funName)
	return verify.RsSp1only(funTargetPath, ewkdir, funName)
}
