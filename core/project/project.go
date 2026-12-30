package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	rustcompile "axe-cr/core/compile"
	"axe-cr/core/compiler"
	"axe-cr/core/config"
	"axe-cr/core/vm"
)

const (
	ProgramFileName = "program.json"
	TraceFileName   = "trace.json"
	programVersion  = 1
)

type Bundle struct {
	Version   int                            `json:"version"`
	Code      []vm.Code                      `json:"code"`
	Functions map[string]config.FunctionMeta `json:"functions"`
}

type Inputs struct {
	Public  vm.PublicInput  `json:"public"`
	Private vm.PrivateInput `json:"private"`
}

type ExecutionResult struct {
	TracePath string
	Steps     int64
}

// Compile builds the VM DSL program and every Rust/SP1 function in functionsDir.
func Compile(vmSourcePath, functionsDir, workDir string) (string, error) {
	source, err := os.ReadFile(vmSourcePath)
	if err != nil {
		return "", fmt.Errorf("read VM source %q: %w", vmSourcePath, err)
	}
	code, err := compiler.Compile(string(source))
	if err != nil {
		return "", fmt.Errorf("compile VM source %q: %w", vmSourcePath, err)
	}
	if len(code) == 0 {
		return "", fmt.Errorf("VM source %q contains no instructions", vmSourcePath)
	}

	entries, err := os.ReadDir(functionsDir)
	if err != nil {
		return "", fmt.Errorf("read SP1 functions directory %q: %w", functionsDir, err)
	}

	type functionBuild struct {
		dir  string
		name string
	}
	functions := make([]functionBuild, 0, len(entries))
	bundle := Bundle{
		Version:   programVersion,
		Code:      code,
		Functions: make(map[string]config.FunctionMeta),
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		functionDir := filepath.Join(functionsDir, entry.Name())
		functionConfig, err := config.LoadFunctionConfig(functionDir)
		if err != nil {
			return "", fmt.Errorf("load function %q config: %w", entry.Name(), err)
		}
		if functionConfig.SourceLanguage != "rs" {
			return "", fmt.Errorf("function %q uses unsupported source language %q", entry.Name(), functionConfig.SourceLanguage)
		}
		if functionConfig.TargetVerify != "sp1only" {
			return "", fmt.Errorf("function %q uses unsupported verification target %q", entry.Name(), functionConfig.TargetVerify)
		}
		if functionConfig.FunctionName == "" ||
			functionConfig.FunctionName == "." ||
			functionConfig.FunctionName == ".." ||
			filepath.Base(functionConfig.FunctionName) != functionConfig.FunctionName ||
			strings.ContainsAny(functionConfig.FunctionName, `/\`) {
			return "", fmt.Errorf("function %q has invalid function_name %q", entry.Name(), functionConfig.FunctionName)
		}
		if functionConfig.ProveType == "" {
			return "", fmt.Errorf("function %q has an empty prove_type", entry.Name())
		}
		if _, exists := bundle.Functions[functionConfig.FunctionName]; exists {
			return "", fmt.Errorf("duplicate SP1 function name %q", functionConfig.FunctionName)
		}

		meta, err := config.LoadFunctionMeta(functionDir)
		if err != nil {
			return "", fmt.Errorf("load function %q metadata: %w", entry.Name(), err)
		}
		reqInput, err := normalizeInputs(meta.ReqInput)
		if err != nil {
			return "", fmt.Errorf("function %q metadata: %w", entry.Name(), err)
		}
		bundle.Functions[functionConfig.FunctionName] = config.FunctionMeta{
			ReqInput:  reqInput,
			ProveType: functionConfig.ProveType,
		}
		functions = append(functions, functionBuild{
			dir:  functionDir,
			name: functionConfig.FunctionName,
		})
	}

	if err := validateBundle(bundle); err != nil {
		return "", err
	}

	programPath := filepath.Join(workDir, ProgramFileName)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return "", fmt.Errorf("create compile output directory %q: %w", workDir, err)
	}
	if err := os.Remove(programPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("remove stale program artifact %q: %w", programPath, err)
	}

	for _, function := range functions {
		targetDir := filepath.Join(workDir, "function", function.name)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return "", fmt.Errorf("create compile output for function %q: %w", function.name, err)
		}
		if err := rustcompile.Rs2Sp1Target(function.dir, targetDir); err != nil {
			return "", fmt.Errorf("compile SP1 function %q: %w", function.name, err)
		}
	}

	if err := writeJSONAtomic(programPath, bundle); err != nil {
		return "", fmt.Errorf("write compiled VM program: %w", err)
	}
	return programPath, nil
}

// Execute runs a compiled project and writes the VM trace into workDir.
func Execute(programPath, inputPath, workDir string) (ExecutionResult, error) {
	bundle, resolvedProgramPath, err := Load(programPath)
	if err != nil {
		return ExecutionResult{}, err
	}
	inputs, err := readInputs(inputPath)
	if err != nil {
		return ExecutionResult{}, err
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return ExecutionResult{}, fmt.Errorf("create execution directory %q: %w", workDir, err)
	}
	tracePath := filepath.Join(workDir, TraceFileName)
	if err := os.Remove(tracePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ExecutionResult{}, fmt.Errorf("remove stale VM trace %q: %w", tracePath, err)
	}

	compileDir := filepath.Dir(resolvedProgramPath)
	env := vm.NewEnvironment(bundle.Functions, compileDir, workDir, "")
	machine := vm.NewExecuteVM(bundle.Code, env, false, true, inputs.Public, inputs.Private, nil)
	if err, positions := machine.Run(); err != nil {
		return ExecutionResult{}, locatedError("execute VM", err, positions)
	}
	redactPrivateTrace(machine.Traces)
	if err := writeJSONAtomic(tracePath, machine.Traces); err != nil {
		return ExecutionResult{}, fmt.Errorf("write VM trace: %w", err)
	}
	return ExecutionResult{TracePath: tracePath, Steps: machine.Lines}, nil
}

func redactPrivateTrace(traces map[int64]vm.TraceStep) {
	for line, step := range traces {
		redacted := &vm.CounterMemoryDiff{}
		if step.Priv != nil {
			for _, change := range step.Priv.StackChanges {
				redacted.StackChanges = append(redacted.StackChanges, vm.CounterStackDiff{
					Addr:   change.Addr,
					PreCnt: change.PreCnt,
					NowCnt: change.NowCnt,
				})
			}
			for _, change := range step.Priv.HeapChanges {
				redacted.HeapChanges = append(redacted.HeapChanges, vm.CounterHeapDiff{
					Addr:   change.Addr,
					PreCnt: change.PreCnt,
					NowCnt: change.NowCnt,
				})
			}
		}
		step.Priv = redacted
		traces[line] = step
	}
}

// Verify replays the VM trace and verifies each SP1 call reached by that trace.
func Verify(programPath, workDir string) error {
	bundle, resolvedProgramPath, err := Load(programPath)
	if err != nil {
		return err
	}
	tracePath := filepath.Join(workDir, TraceFileName)
	traceFile, err := os.Open(tracePath)
	if err != nil {
		return fmt.Errorf("open VM trace %q: %w", tracePath, err)
	}
	defer traceFile.Close()

	var traces map[int64]vm.TraceStep
	decoder := json.NewDecoder(traceFile)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&traces); err != nil {
		return fmt.Errorf("decode VM trace %q: %w", tracePath, err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return fmt.Errorf("decode VM trace %q: %w", tracePath, err)
	}
	if len(traces) == 0 {
		return fmt.Errorf("VM trace %q is empty", tracePath)
	}

	compileDir := filepath.Dir(resolvedProgramPath)
	env := vm.NewEnvironment(bundle.Functions, compileDir, workDir, "")
	machine := vm.NewReplayVM(bundle.Code, false, true, env, vm.PublicInput{}, vm.PrivateInput{}, nil)
	machine.Traces = traces
	if err, positions := machine.Replay(); err != nil {
		return locatedError("verify VM trace and SP1 proofs", err, positions)
	}
	return nil
}

// Load reads a compiled program from either its artifact path or compile directory.
func Load(path string) (Bundle, string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Bundle{}, "", fmt.Errorf("stat compiled program %q: %w", path, err)
	}
	if info.IsDir() {
		path = filepath.Join(path, ProgramFileName)
	}
	file, err := os.Open(path)
	if err != nil {
		return Bundle{}, "", fmt.Errorf("open compiled program %q: %w", path, err)
	}
	defer file.Close()

	var bundle Bundle
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&bundle); err != nil {
		return Bundle{}, "", fmt.Errorf("decode compiled program %q: %w", path, err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Bundle{}, "", fmt.Errorf("decode compiled program %q: %w", path, err)
	}
	if err := validateBundle(bundle); err != nil {
		return Bundle{}, "", fmt.Errorf("invalid compiled program %q: %w", path, err)
	}
	return bundle, path, nil
}

func normalizeInputs(inputs []string) ([]string, error) {
	normalized := make([]string, len(inputs))
	for i, input := range inputs {
		switch strings.ToLower(strings.TrimSpace(input)) {
		case "i64", "int64":
			normalized[i] = "I64"
		case "bytes", "[]byte":
			normalized[i] = "BYTES"
		default:
			return nil, fmt.Errorf("unsupported input type %q at index %d", input, i)
		}
	}
	return normalized, nil
}

func validateBundle(bundle Bundle) error {
	if bundle.Version != programVersion {
		return fmt.Errorf("unsupported program version %d", bundle.Version)
	}
	if len(bundle.Code) == 0 {
		return fmt.Errorf("compiled program contains no VM instructions")
	}
	if err := vm.ValidateCode(bundle.Code); err != nil {
		return fmt.Errorf("invalid VM bytecode: %w", err)
	}
	for functionName, meta := range bundle.Functions {
		if functionName == "" || functionName == "." || functionName == ".." ||
			filepath.Base(functionName) != functionName || strings.ContainsAny(functionName, `/\`) {
			return fmt.Errorf("invalid SP1 function name %q", functionName)
		}
		if meta.ProveType == "" {
			return fmt.Errorf("function %q has an empty prove type", functionName)
		}
		for _, inputType := range meta.ReqInput {
			if inputType != "I64" && inputType != "BYTES" {
				return fmt.Errorf("function %q has unsupported input type %q", functionName, inputType)
			}
		}
	}
	callSites := make(map[string]int)
	for pc, instruction := range bundle.Code {
		if instruction.OpCode.Code != vm.OP_CALL_RS {
			continue
		}
		if len(instruction.ArgContent) == 0 || len(instruction.ArgType) == 0 {
			return fmt.Errorf("VM instruction %d has an incomplete SP1 call", pc)
		}
		callName := string(instruction.ArgContent[0].ArgContentBytesIfSurface)
		suffix := strings.LastIndex(callName, "__internal_")
		if suffix <= 0 {
			return fmt.Errorf("VM instruction %d has an invalid SP1 call name %q", pc, callName)
		}
		callIndex, err := strconv.Atoi(callName[suffix+len("__internal_"):])
		if err != nil || callIndex < 0 || callIndex > 127 {
			return fmt.Errorf("VM instruction %d has an invalid SP1 call index in %q", pc, callName)
		}
		functionName := callName[:suffix]
		meta, exists := bundle.Functions[functionName]
		if !exists {
			return fmt.Errorf("VM instruction %d calls SP1 function %q, which was not compiled", pc, functionName)
		}
		if previousPC, exists := callSites[callName]; exists {
			return fmt.Errorf("VM instructions %d and %d reuse SP1 call identifier %q", previousPC, pc, callName)
		}
		callSites[callName] = pc
		if len(instruction.ArgContent) != len(meta.ReqInput)+1 ||
			len(instruction.ArgType) != len(meta.ReqInput)+1 {
			return fmt.Errorf(
				"VM instruction %d calls %q with %d input(s), but metadata requires %d",
				pc,
				functionName,
				len(instruction.ArgContent)-1,
				len(meta.ReqInput),
			)
		}
		for i, inputType := range meta.ReqInput {
			argType := instruction.ArgType[i+1].Type
			switch inputType {
			case "I64":
				if argType != vm.PUB_I64 && argType != vm.PRIV_I64 {
					return fmt.Errorf("VM instruction %d input %d for %q must be int64", pc, i, functionName)
				}
			case "BYTES":
				if argType != vm.PUB_BYTES && argType != vm.PRIV_BYTES {
					return fmt.Errorf("VM instruction %d input %d for %q must be bytes", pc, i, functionName)
				}
			default:
				return fmt.Errorf("function %q has unsupported input type %q", functionName, inputType)
			}
		}
	}
	return nil
}

func readInputs(path string) (Inputs, error) {
	if path == "" {
		return Inputs{}, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return Inputs{}, fmt.Errorf("open VM input %q: %w", path, err)
	}
	defer file.Close()

	var inputs Inputs
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&inputs); err != nil {
		return Inputs{}, fmt.Errorf("decode VM input %q: %w", path, err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Inputs{}, fmt.Errorf("decode VM input %q: %w", path, err)
	}
	return inputs, nil
}

func writeJSONAtomic(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".puprivm-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary output: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)

	encoder := json.NewEncoder(file)
	if err := encoder.Encode(value); err != nil {
		_ = file.Close()
		return fmt.Errorf("encode JSON: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync JSON: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close JSON: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace %q: %w", path, err)
	}
	return nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}

func locatedError(action string, err error, positions []vm.TokPos) error {
	if len(positions) == 0 {
		return fmt.Errorf("%s: %w", action, err)
	}
	position := positions[0]
	return fmt.Errorf("%s at line %d, column %d: %w", action, position.Line, position.Col, err)
}
