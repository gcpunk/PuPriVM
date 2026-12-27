package vm

import (
	"axe-cr/core/bridge"
	"axe-cr/core/config"
	"axe-cr/core/execute"
	"errors"
	"fmt"
	"path/filepath"
)

type Environment struct {
	// 执行者函数区域
	// idx -> input slice idx
	ReadInt64  func(dataPosOnChain []byte) (int64, error)
	ReadBytes  func(dataPosOnChain []byte) ([]byte, error)
	WriteInt64 func(dataPosOnChain []byte, data int64) error
	WriteBytes func(dataPosOnChain []byte, data []byte) error
	CallRS     func(funName string, ini map[int]int64, inb map[int][]byte, idx int8) (*execute.RsSp1Result, error)
	CallC      func(funName string, ini map[int]int64, inb map[int][]byte, idx int8) ([][]byte, error)
	CallCpp    func(funName string, ini map[int]int64, inb map[int][]byte, idx int8) ([][]byte, error)

	// replay area
	VerifyRS  func(funName string, idx int8) error
	VerifyC   func(funName string, idx int8) error
	VerifyCpp func(funName string, idx int8) error

	// todo 验证者函数区域（无法解密，只能根据提供是 hash sum 来比较）
	// Input 验证哈希 proof 和哈希链上比较
	// Output 验证加密 proof

	// 数据区域
	Funcs   map[string]*config.FunctionMeta
	ExeDir  string
	WorkDir string
	Mode    string
}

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

	e.ReadInt64 = func(dataPosOnChain []byte) (int64, error) {
		return bridge.ReadInt64(dataPosOnChain)
	}
	e.ReadBytes = func(dataPosOnChain []byte) ([]byte, error) {
		return bridge.ReadBytes(dataPosOnChain)
	}

	e.WriteInt64 = func(dataPosOnChain []byte, data int64) error {
		return bridge.WriteInt64(dataPosOnChain, data)
	}
	e.WriteBytes = func(dataPosOnChain []byte, data []byte) error {
		return bridge.WriteBytes(dataPosOnChain, data)
	}

	e.CallRS = func(funName string, ini map[int]int64, inb map[int][]byte, idx int8) (*execute.RsSp1Result, error) {
		function, ok := e.Funcs[funName]
		if !ok || function == nil {
			return nil, fmt.Errorf("function %q not found in environment", funName)
		}
		tv := function.TargetVerify
		wkdir := filepath.Join(workDir, "function", fmt.Sprintf("%v_%v", funName, idx))
		res, err := bridge.CallRS(exeDir, wkdir, funName, tv, ini, inb, mode)
		if err != nil {
			return nil, err
		}
		return res, nil
	}
	e.CallC = func(funName string, ini map[int]int64, inb map[int][]byte, idx int8) ([][]byte, error) {
		return nil, errors.New("coming soon")
	}
	e.CallCpp = func(funName string, ini map[int]int64, inb map[int][]byte, idx int8) ([][]byte, error) {
		return nil, errors.New("coming soon")
	}

	e.VerifyRS = func(funName string, idx int8) error {
		function, ok := e.Funcs[funName]
		if !ok || function == nil {
			return fmt.Errorf("function %q not found in environment", funName)
		}
		tv := function.TargetVerify

		// rust verify program load ranDir for proof.bin, won't analyze higher file dir tree organization
		ranDir := filepath.Join(workDir, "function", fmt.Sprintf("%v_%v", funName, idx))
		err := bridge.VerifyRS(exeDir, ranDir, funName, tv)
		if err != nil {
			return err
		}
		return nil
	}
	e.VerifyC = func(funName string, idx int8) error {
		return errors.New("coming soon")
	}
	e.VerifyCpp = func(funName string, idx int8) error {
		return errors.New("coming soon")
	}
	return e
}
