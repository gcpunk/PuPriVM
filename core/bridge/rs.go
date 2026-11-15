package bridge

import (
	"axe-cr/core/execute"
	"axe-cr/core/utils"
	"axe-cr/core/verify"
	"fmt"
	"path/filepath"
)

func CallRS(exeDir, wkdir, funName, targetVerify string, ini map[int]int64, inb map[int][]byte, mode string) (*execute.RsSp1Result, error) {
	funTargetPath := filepath.Join(exeDir, "function", funName)

	// build input file
	inputFilePath, err := utils.SerializeSP1input(ini, inb, wkdir)
	if err != nil {
		return nil, err
	}

	switch targetVerify {
	case "sp1only":
		res, err := execute.RsSp1only(funTargetPath, funName, inputFilePath, mode, wkdir)
		if err != nil {
			return nil, err
		}
		return &res, nil
	case "joltonly":
		// todo
		return nil, nil
	case "sp1tdx":
		// todo
		return nil, nil
	case "jolttdx":
		// todo
		return nil, nil
	default:
		return nil, fmt.Errorf("unknown verify target: %s", targetVerify)
	}
}

func VerifyRS(exeDir, ewkdir, funName, targetVerify string) error {
	funTargetPath := filepath.Join(exeDir, "function", funName)

	switch targetVerify {
	case "sp1only":
		return verify.RsSp1only(funTargetPath, ewkdir, funName)
	case "joltonly":
		// todo
		return nil
	case "sp1tdx":
		// todo
		return nil
	case "jolttdx":
		// todo
		return nil
	default:
		return fmt.Errorf("unknown verify target: %s", targetVerify)
	}

}
