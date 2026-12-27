package vm

import (
	"axe-cr/core/bridge"
	"axe-cr/core/config"
	"axe-cr/core/execute"
	"fmt"
	"path/filepath"
)

type Environment struct {
	CallRS func(funName string, ini map[int]int64, inb map[int][]byte, idx int8) (*execute.RsSp1Result, error)

	VerifyRS func(funName string, idx int8) error

	Funcs   map[string]*config.FunctionMeta
	ExeDir  string
	WorkDir string
	Mode    string
}

// NewEnvironment builds execution and replay adapters for the supplied functions.
func NewEnvironment(
	funcs map[string]config.FunctionMeta,
	exeDir,
	workDir,
	mode string,
) *Environment {
	e := &Environment{
		Funcs:   make(map[string]*config.FunctionMeta),
		ExeDir:  exeDir,
		WorkDir: workDir,
		Mode:    mode,
	}
	for name, function := range funcs {
		meta := function
		e.Funcs[name] = &meta
	}

	e.CallRS = func(funName string, ini map[int]int64, inb map[int][]byte, idx int8) (*execute.RsSp1Result, error) {
		function, ok := e.Funcs[funName]
		if !ok || function == nil {
			return nil, fmt.Errorf("function %q not found in environment", funName)
		}
		wkdir := filepath.Join(workDir, "function", fmt.Sprintf("%v_%v", funName, idx))
		functionMode := function.ProveType
		if functionMode == "" {
			functionMode = mode
		}
		res, err := bridge.CallRS(exeDir, wkdir, funName, ini, inb, functionMode)
		if err != nil {
			return nil, err
		}
		return res, nil
	}

	e.VerifyRS = func(funName string, idx int8) error {
		function, ok := e.Funcs[funName]
		if !ok || function == nil {
			return fmt.Errorf("function %q not found in environment", funName)
		}

		ranDir := filepath.Join(workDir, "function", fmt.Sprintf("%v_%v", funName, idx))
		err := bridge.VerifyRS(exeDir, ranDir, funName)
		if err != nil {
			return err
		}
		return nil
	}
	return e
}
