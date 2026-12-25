package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCLIReportsUnsupportedWorkflowsAsJSON(t *testing.T) {
	functionConfigs := map[string]string{
		"unsupported language": `{"source_language":"cpp","target_vrf":"sp1only","function_name":"example"}`,
		"unsupported target":   `{"source_language":"rs","target_vrf":"joltonly","function_name":"example"}`,
	}
	functionDirs := make(map[string]string, len(functionConfigs))
	for name, content := range functionConfigs {
		functionDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(functionDir, "axe_fn.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		functionDirs[name] = functionDir
	}

	programDir := t.TempDir()
	sceFunctionDir := filepath.Join(programDir, "src", "functions", "cpp_fn")
	if err := os.MkdirAll(sceFunctionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(sceFunctionDir, "axe_fn.json"),
		[]byte(`{"source_language":"cpp","target_vrf":"sp1only","function_name":"example"}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		args        []string
		wantMessage string
	}{
		{
			name:        "unsupported function language",
			args:        []string{"compile", "--fnpath", functionDirs["unsupported language"]},
			wantMessage: "unsupported source language: cpp",
		},
		{
			name:        "unsupported verification target",
			args:        []string{"compile", "--fnpath", functionDirs["unsupported target"]},
			wantMessage: "unsupported target verify: joltonly",
		},
		{
			name:        "SCE compile identifies unsupported function",
			args:        []string{"compile-sce", "--path", programDir},
			wantMessage: `source language "cpp" with target "sp1only" is not implemented`,
		},
		{
			name:        "SCE execution is not implemented",
			args:        []string{"execute-sce"},
			wantMessage: "execute-sce is not implemented",
		},
		{
			name:        "SCE verification is not implemented",
			args:        []string{"verify-sce"},
			wantMessage: "verify-sce is not implemented",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			err := runCLI(tt.args, &output)
			if err == nil {
				t.Fatal("runCLI() error = nil, want an error")
			}

			var result Output
			if decodeErr := json.Unmarshal(output.Bytes(), &result); decodeErr != nil {
				t.Fatalf("output is not valid JSON: %v; output: %s", decodeErr, output.String())
			}
			if result.Status != "error" {
				t.Errorf("status = %q, want %q", result.Status, "error")
			}
			if !strings.Contains(result.Message, tt.wantMessage) {
				t.Errorf("message = %q, want it to contain %q", result.Message, tt.wantMessage)
			}
		})
	}
}

func TestCompileKeepsSubprocessOutputOutOfJSON(t *testing.T) {
	functionDir := t.TempDir()
	functionConfig := []byte(`{"source_language":"rs","target_vrf":"sp1only","function_name":"example"}`)
	if err := os.WriteFile(filepath.Join(functionDir, "axe_fn.json"), functionConfig, 0o600); err != nil {
		t.Fatal(err)
	}

	binDir := t.TempDir()
	cargoPath := filepath.Join(binDir, "cargo")
	if err := os.WriteFile(cargoPath, []byte("#!/bin/sh\nprintf 'cargo output\\n'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	var output bytes.Buffer
	if err := runCLI(
		[]string{"compile", "--fnpath", functionDir, "--wkdir", filepath.Join(t.TempDir(), "target")},
		&output,
	); err != nil {
		t.Fatalf("runCLI() error = %v", err)
	}

	var result Output
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatalf("output is not a single JSON response: %v; output: %s", err, output.String())
	}
	if result.Status != "success" {
		t.Errorf("status = %q, want %q", result.Status, "success")
	}
}
