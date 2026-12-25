package compile

import (
	"axe-cr/core/config"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

func SceFunctions(programPath, workdir string) error {
	// 列出 src/functions 目录下的 function name
	basePath := filepath.Join(programPath, "src", "functions")
	functions, err := os.ReadDir(basePath)
	if err != nil {
		return fmt.Errorf("read functions directory %q: %w", basePath, err)
	}
	var functionNames []string
	for _, entry := range functions {
		if entry.IsDir() {
			functionNames = append(functionNames, entry.Name())
		}
		continue
	}

	// 编译它们
	for _, functionName := range functionNames {
		// 读取配置文件
		cfgPath := filepath.Join(basePath, functionName, "axe_fn.json")
		cfgBytes, err := os.ReadFile(cfgPath)
		if err != nil {
			return fmt.Errorf("read function config %q: %w", cfgPath, err)
		}

		// 解析配置
		var cfg config.AxeFunctionConfig
		err = json.Unmarshal(cfgBytes, &cfg)
		if err != nil {
			return fmt.Errorf("parse function config %q: %w", cfgPath, err)
		}

		switch cfg.SourceLanguage {
		case "rs":
			if cfg.TargetVerify != "sp1only" {
				return fmt.Errorf("compile function %q: unsupported target verify %q", functionName, cfg.TargetVerify)
			}
			if err := Rs2Sp1Target(filepath.Join(basePath, functionName), workdir); err != nil {
				return fmt.Errorf("compile function %q: %w", functionName, err)
			}
		case "cpp", "c":
			return fmt.Errorf(
				"compile function %q: source language %q with target %q is not implemented",
				functionName,
				cfg.SourceLanguage,
				cfg.TargetVerify,
			)
		default:
			return fmt.Errorf("compile function %q: unsupported source language %q", functionName, cfg.SourceLanguage)
		}
	}

	return nil
}

func SmartContract(programPath, workdir string) error {
	scSetPath := filepath.Join(programPath, "src", "entries")
	scPathEntries, err := os.ReadDir(scSetPath)
	if err != nil {
		return err
	}
	var scPaths []string
	for _, scPathEntry := range scPathEntries {
		if !scPathEntry.IsDir() {
			scPaths = append(scPaths, scPathEntry.Name())
		}
		continue
	}

	// 编译为字节码

	// todo

	return nil
}
