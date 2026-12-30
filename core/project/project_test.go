package project

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"axe-cr/core/compiler"
	"axe-cr/core/config"
	"axe-cr/core/execute"
	"axe-cr/core/vm"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCompileBuildsVMAndEverySP1Function(t *testing.T) {
	root := t.TempDir()
	sourcePath := filepath.Join(root, "main.vm")
	functionsDir := filepath.Join(root, "functions")
	workDir := filepath.Join(root, "build")
	writeFile(t, sourcePath, "alloc value pub_i64\ncall_rs sp1_a__internal_0 value\noutput value\n")
	writeFile(t, filepath.Join(functionsDir, "first", "axe_fn.json"),
		`{"source_language":"rs","target_vrf":"sp1only","function_name":"sp1_a","prove_type":"PLONK"}`)
	writeFile(t, filepath.Join(functionsDir, "first", "axe_meta.json"), `{"req_input":["int64"]}`)
	writeFile(t, filepath.Join(functionsDir, "second", "axe_fn.json"),
		`{"source_language":"rs","target_vrf":"sp1only","function_name":"sp1_b","prove_type":"GROTH16"}`)
	writeFile(t, filepath.Join(functionsDir, "second", "axe_meta.json"), `{"req_input":[]}`)

	binDir := t.TempDir()
	cargoLog := filepath.Join(root, "cargo.log")
	cargoPath := filepath.Join(binDir, "cargo")
	writeFile(t, cargoPath, "#!/bin/sh\nprintf '%s\\n' \"$PWD\" >> \"$CARGO_TEST_LOG\"\n")
	if err := os.Chmod(cargoPath, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CARGO_TEST_LOG", cargoLog)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	programPath, err := Compile(sourcePath, functionsDir, workDir)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if programPath != filepath.Join(workDir, ProgramFileName) {
		t.Fatalf("program path = %q", programPath)
	}

	bundle, _, err := Load(workDir)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(bundle.Code) != 3 || len(bundle.Functions) != 2 {
		t.Fatalf("bundle has %d instructions and %d functions, want 3 and 2", len(bundle.Code), len(bundle.Functions))
	}
	if got := bundle.Functions["sp1_a"].ReqInput; len(got) != 1 || got[0] != "I64" {
		t.Fatalf("normalized SP1 input metadata = %v, want [I64]", got)
	}

	compiledFunctions, err := os.ReadFile(cargoLog)
	if err != nil {
		t.Fatalf("read cargo invocation log: %v", err)
	}
	if got := strings.Count(strings.TrimSpace(string(compiledFunctions)), "\n") + 1; got != 2 {
		t.Fatalf("cargo build count = %d, want every function (2)", got)
	}
}

func TestSP1CallExampleIsConsistent(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "sp1-call")
	source, err := os.ReadFile(filepath.Join(root, "main.vm"))
	if err != nil {
		t.Fatalf("read example VM source: %v", err)
	}
	code, err := compiler.Compile(string(source))
	if err != nil {
		t.Fatalf("compile example VM source: %v", err)
	}

	functionDir := filepath.Join(root, "functions", "add_payload_len")
	functionConfig, err := config.LoadFunctionConfig(functionDir)
	if err != nil {
		t.Fatalf("load example function config: %v", err)
	}
	if functionConfig.SourceLanguage != "rs" ||
		functionConfig.TargetVerify != "sp1only" ||
		functionConfig.FunctionName != "add_payload_len" {
		t.Fatalf("example function config = %+v", functionConfig)
	}
	meta, err := config.LoadFunctionMeta(functionDir)
	if err != nil {
		t.Fatalf("load example function metadata: %v", err)
	}
	reqInput, err := normalizeInputs(meta.ReqInput)
	if err != nil {
		t.Fatalf("normalize example function inputs: %v", err)
	}
	bundle := Bundle{
		Version: programVersion,
		Code:    code,
		Functions: map[string]config.FunctionMeta{
			functionConfig.FunctionName: {
				ReqInput:  reqInput,
				ProveType: functionConfig.ProveType,
			},
		},
	}
	if err := validateBundle(bundle); err != nil {
		t.Fatalf("validate example program bundle: %v", err)
	}
}

func TestExecuteRedactsPrivateValuesAndTraceStillReplays(t *testing.T) {
	root := t.TempDir()
	code, err := compiler.Compile(
		"input secret_count priv_i64 0\n" +
			"input secret_data priv_bytes 0\n" +
			"drop secret_count\n" +
			"drop secret_data\n",
	)
	if err != nil {
		t.Fatalf("compile source: %v", err)
	}
	programPath := filepath.Join(root, ProgramFileName)
	bundle := Bundle{Version: programVersion, Code: code, Functions: map[string]config.FunctionMeta{}}
	if err := writeJSONAtomic(programPath, bundle); err != nil {
		t.Fatalf("write bundle: %v", err)
	}

	const privateCount int64 = 987654321012345678
	inputPath := filepath.Join(root, "input.json")
	if err := writeJSONAtomic(inputPath, Inputs{
		Private: vm.PrivateInput{
			Int64: []int64{privateCount},
			Bytes: [][]byte{[]byte("do-not-write-private-input-to-trace")},
		},
	}); err != nil {
		t.Fatalf("write inputs: %v", err)
	}

	executionDir := filepath.Join(root, "execution")
	result, err := Execute(programPath, inputPath, executionDir)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	traceData, err := os.ReadFile(result.TracePath)
	if err != nil {
		t.Fatalf("read trace: %v", err)
	}
	if strings.Contains(string(traceData), "do-not-write-private-input-to-trace") ||
		strings.Contains(string(traceData), "987654321012345678") {
		t.Fatal("persisted trace contains a private input value")
	}
	var traces map[int64]vm.TraceStep
	if err := json.Unmarshal(traceData, &traces); err != nil {
		t.Fatalf("decode trace: %v", err)
	}
	for line, step := range traces {
		if step.Priv == nil {
			t.Fatalf("trace step %d has no private-memory metadata", line)
		}
		for _, change := range step.Priv.StackChanges {
			if change.Pre != 0 || change.Now != 0 {
				t.Fatalf("trace step %d contains a private stack value: %+v", line, change)
			}
		}
		for _, change := range step.Priv.HeapChanges {
			if len(change.Pre) != 0 || len(change.Now) != 0 {
				t.Fatalf("trace step %d contains private heap bytes", line)
			}
		}
	}
	if err := Verify(programPath, executionDir); err != nil {
		t.Fatalf("Verify() with redacted private trace error = %v", err)
	}
}

func TestLoadRejectsMalformedBytecode(t *testing.T) {
	tests := []struct {
		name string
		code []vm.Code
	}{
		{
			name: "short arithmetic instruction",
			code: []vm.Code{{
				OpCode:       vm.OpWrap{Code: vm.OP_ADD},
				ArgType:      []vm.ArgTypeWrap{{Type: vm.PUB_I64}},
				IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: true}},
				ArgContent:   []vm.ArgContWrap{{ArgContentInt64IfSurface: 1}},
			}},
		},
		{
			name: "invalid output type",
			code: []vm.Code{{
				OpCode:       vm.OpWrap{Code: vm.OP_OUTPUT},
				ArgType:      []vm.ArgTypeWrap{{Type: vm.PRIV_I64}},
				IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: false}},
				ArgContent:   []vm.ArgContWrap{{ArgContent: "secret"}},
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			programPath := filepath.Join(t.TempDir(), ProgramFileName)
			bundle := Bundle{Version: programVersion, Code: tt.code, Functions: map[string]config.FunctionMeta{}}
			if err := writeJSONAtomic(programPath, bundle); err != nil {
				t.Fatalf("write bundle: %v", err)
			}
			if _, _, err := Load(programPath); err == nil {
				t.Fatal("Load() accepted malformed bytecode")
			}
		})
	}
}

func TestVerifyReplaysVMAndVerifiesReachedSP1Calls(t *testing.T) {
	root := t.TempDir()
	compileDir := filepath.Join(root, "build")
	executionDir := filepath.Join(root, "run")
	if err := os.MkdirAll(compileDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(executionDir, 0o700); err != nil {
		t.Fatal(err)
	}

	code, err := compileSource("call_rs sp1_a__internal_0\n")
	if err != nil {
		t.Fatalf("compileSource() error = %v", err)
	}
	bundle := Bundle{
		Version: programVersion,
		Code:    code,
		Functions: map[string]config.FunctionMeta{
			"sp1_a": {ProveType: "PLONK"},
		},
	}
	if err := writeJSONAtomic(filepath.Join(compileDir, ProgramFileName), bundle); err != nil {
		t.Fatalf("write bundle: %v", err)
	}

	pvPath := filepath.Join(root, "pv.txt")
	reportPath := filepath.Join(root, "report.json")
	proofPath := filepath.Join(root, "proof.bin")
	vkeyPath := filepath.Join(root, "vkey.txt")
	writeFile(t, pvPath, "020000000002000000000200000000")
	writeFile(t, reportPath, "{}")
	writeFile(t, proofPath, "proof")
	writeFile(t, vkeyPath, "vkey")

	env := vm.NewEnvironment(bundle.Functions, compileDir, executionDir, "")
	env.CallRS = func(string, map[int]int64, map[int][]byte, int8) (*execute.RsSp1Result, error) {
		return &execute.RsSp1Result{
			PvPath:   pvPath,
			RpPath:   reportPath,
			PfPath:   proofPath,
			VkeyPath: vkeyPath,
		}, nil
	}
	machine := vm.NewExecuteVM(code, env, false, true, vm.PublicInput{}, vm.PrivateInput{}, nil)
	if err, _ := machine.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if err := writeJSONAtomic(filepath.Join(executionDir, TraceFileName), machine.Traces); err != nil {
		t.Fatalf("write trace: %v", err)
	}

	binDir := t.TempDir()
	verifyLog := filepath.Join(root, "verify.log")
	verifyCommand := filepath.Join(binDir, "vrfrssp1only")
	writeFile(t, verifyCommand, "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$VERIFY_TEST_LOG\"\nprintf '{\"status\":\"success\"}\\n'\n")
	if err := os.Chmod(verifyCommand, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VERIFY_TEST_LOG", verifyLog)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := Verify(compileDir, executionDir); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	args, err := os.ReadFile(verifyLog)
	if err != nil {
		t.Fatalf("read verifier invocation log: %v", err)
	}
	if !strings.Contains(string(args), "--function-name sp1_a") {
		t.Fatalf("SP1 verifier was not called for replayed function: %s", args)
	}
}

func TestVerifyRejectsTamperedVMTrace(t *testing.T) {
	root := t.TempDir()
	programPath := filepath.Join(root, ProgramFileName)
	code, err := compileSource("alloc result pub_i64\nadd 20 22 result\n")
	if err != nil {
		t.Fatalf("compileSource() error = %v", err)
	}
	bundle := Bundle{Version: programVersion, Code: code, Functions: map[string]config.FunctionMeta{}}
	if err := writeJSONAtomic(programPath, bundle); err != nil {
		t.Fatalf("write bundle: %v", err)
	}

	executor := vm.NewExecuteVM(code, nil, false, true, vm.PublicInput{}, vm.PrivateInput{}, nil)
	if err, _ := executor.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	step := executor.Traces[2]
	step.Pub.StackChanges[0].Now++
	executor.Traces[2] = step
	tracePath := filepath.Join(root, TraceFileName)
	if err := writeJSONAtomic(tracePath, executor.Traces); err != nil {
		t.Fatal(err)
	}

	if err := Verify(programPath, root); err == nil {
		t.Fatal("Verify() accepted a tampered VM trace")
	}
}

func compileSource(source string) ([]vm.Code, error) {
	return compiler.Compile(source)
}
