package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type AxeFunctionConfig struct {
	SourceLanguage string `json:"source_language"`
	TargetVerify   string `json:"target_vrf"`
	FunctionName   string `json:"function_name"`
	ProveType      string `json:"prove_type"`
}

type AxeFunctionMeta struct {
	ReqInput []string `json:"req_input"`
}

// FunctionMeta 描述 VM 调用外部函数所需的最少元数据。
type FunctionMeta struct {
	ReqInput  []string `json:"req_input"`
	ProveType string   `json:"prove_type,omitempty"`
}

// LoadFunctionConfig reads the axe_fn.json configuration for a function.
func LoadFunctionConfig(functionPath string) (*AxeFunctionConfig, error) {
	cfgPath := filepath.Join(functionPath, "axe_fn.json")
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, err
	}
	var cfg AxeFunctionConfig
	err = json.Unmarshal(cfgBytes, &cfg)
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

// LoadFunctionMeta reads the VM call signature from axe_meta.json.
func LoadFunctionMeta(functionPath string) (*AxeFunctionMeta, error) {
	cfgPath := filepath.Join(functionPath, "axe_meta.json")
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, err
	}
	var meta AxeFunctionMeta
	if err := json.Unmarshal(cfgBytes, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}
