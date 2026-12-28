package compiler

import (
	"errors"
	"testing"

	"axe-cr/core/vm"
)

func TestCompileAndReplayIntegerProgram(t *testing.T) {
	code, err := Compile(`
# arithmetic program
alloc result pub_i64
add 20 22 result
output result
`)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if len(code) != 3 || code[0].OpCode.Code != vm.OP_ALLOC || code[1].OpCode.Code != vm.OP_ADD || code[2].OpCode.Code != vm.OP_OUTPUT {
		t.Fatalf("compiled opcodes = %#v, want ALLOC, ADD, OUTPUT", code)
	}

	executor := vm.NewExecuteVM(code, nil, false, true, vm.PublicInput{}, vm.PrivateInput{}, nil)
	if err, _ := executor.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	replay := vm.NewReplayVM(code, false, true, nil, vm.PublicInput{}, vm.PrivateInput{}, nil)
	replay.Traces = executor.Traces
	if err, _ := replay.Replay(); err != nil {
		t.Fatalf("Replay() error = %v", err)
	}
	resultPtr := replay.Vars["result"]
	if got, ok := replay.Mem.Stack[resultPtr.Pointer]; !ok || got != 42 {
		t.Fatalf("replayed result = (%d, %t), want (42, true)", got, ok)
	}
}

func TestCompileByteLiteralsAndVariableUpdates(t *testing.T) {
	source := `
alloc left pub_bytes 5
update left "a b"
alloc right pub_bytes 3
update right left
alloc same pub_i64
eq_bytes left right same
output same left
`
	code, err := Compile(source)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	executor := vm.NewExecuteVM(code, nil, false, true, vm.PublicInput{}, vm.PrivateInput{}, nil)
	if err, _ := executor.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	replay := vm.NewReplayVM(code, false, true, nil, vm.PublicInput{}, vm.PrivateInput{}, nil)
	replay.Traces = executor.Traces
	if err, _ := replay.Replay(); err != nil {
		t.Fatalf("Replay() error = %v", err)
	}
	resultPtr := replay.Vars["same"]
	if got, ok := replay.Mem.Stack[resultPtr.Pointer]; !ok || got != 1 {
		t.Fatalf("byte equality result = (%d, %t), want (1, true)", got, ok)
	}
	bytesPtr := replay.Vars["left"]
	if got, ok := replay.Mem.Heap[bytesPtr.Pointer]; !ok || string(got) != "a b" {
		t.Fatalf("byte value = (%q, %t), want (%q, true)", got, ok, "a b")
	}
}

func TestCompileTypedInputsAndReplayMixedInputTypes(t *testing.T) {
	source := `
input count pub_i64 0
input payload pub_bytes 0
alloc total pub_i64
alloc matches pub_i64
add count 1 total
eq_bytes payload "hello" matches
output total matches
`
	code, err := Compile(source)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	executor := vm.NewExecuteVM(
		code,
		nil,
		false,
		true,
		vm.PublicInput{Int64: []int64{41}, Bytes: [][]byte{[]byte("hello")}},
		vm.PrivateInput{},
		nil,
	)
	if err, _ := executor.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	replay := vm.NewReplayVM(
		code,
		false,
		true,
		nil,
		vm.PublicInput{Int64: []int64{41}, Bytes: [][]byte{[]byte("hello")}},
		vm.PrivateInput{},
		nil,
	)
	replay.Traces = executor.Traces
	if err, _ := replay.Replay(); err != nil {
		t.Fatalf("Replay() error = %v", err)
	}
	totalPtr := replay.Vars["total"]
	if got, ok := replay.Mem.Stack[totalPtr.Pointer]; !ok || got != 42 {
		t.Fatalf("total = (%d, %t), want (42, true)", got, ok)
	}
	matchesPtr := replay.Vars["matches"]
	if got, ok := replay.Mem.Stack[matchesPtr.Pointer]; !ok || got != 1 {
		t.Fatalf("matches = (%d, %t), want (1, true)", got, ok)
	}
}

func TestCompileRejectsInvalidProgramsWithSourcePosition(t *testing.T) {
	tests := []struct {
		name   string
		source string
		line   int64
	}{
		{name: "unknown instruction", source: "nope x\n", line: 1},
		{name: "undeclared variable", source: "add x 1 result\n", line: 1},
		{name: "type mismatch", source: "alloc data pub_bytes 1\nadd data 1 result\n", line: 2},
		{name: "bad instruction arity", source: "drop\n", line: 1},
		{name: "unterminated string", source: "alloc data pub_bytes 3\nupdate data \"no close\n", line: 2},
		{name: "negative heap size", source: "alloc data pub_bytes -1\n", line: 1},
		{name: "negative input index", source: "input value pub_i64 -1\n", line: 1},
		{name: "unknown input type", source: "input value iso_i64 0\n", line: 1},
		{name: "duplicate input slot", source: "input first pub_i64 0\ninput second pub_i64 0\n", line: 2},
		{name: "output is not final", source: "alloc value pub_i64\noutput value\ninput\n", line: 3},
		{name: "invalid call index", source: "call_rs hash__internal_128\n", line: 1},
		{name: "duplicate variable", source: "alloc value pub_i64\nalloc value pub_i64\n", line: 2},
		{name: "private output", source: "alloc secret priv_i64\noutput secret\n", line: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Compile(tt.source)
			var compileErr *CompileError
			if !errors.As(err, &compileErr) {
				t.Fatalf("Compile() error = %v, want CompileError", err)
			}
			if compileErr.Position.Line != tt.line || compileErr.Position.Col <= 0 {
				t.Fatalf("error position = %+v, want line %d and positive column", compileErr.Position, tt.line)
			}
		})
	}
}

func TestCompileEmitsSourcePositionsAndRSCall(t *testing.T) {
	code, err := Compile("alloc value pub_i64\ncall_rs hash__internal_0 value\n")
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	call := code[1]
	if call.OpCode.Code != vm.OP_CALL_RS || call.OpCode.TokenPos.Line != 2 {
		t.Fatalf("call opcode position = %+v, want OP_CALL_RS on line 2", call.OpCode)
	}
	if len(call.ArgContent) != 2 || string(call.ArgContent[0].ArgContentBytesIfSurface) != "hash__internal_0" {
		t.Fatalf("compiled call arguments = %+v, want function name and one input", call.ArgContent)
	}
	if !call.IsArgSurface[0].IsSurface || call.IsArgSurface[1].IsSurface {
		t.Fatalf("compiled call surface flags = %+v, want [true false]", call.IsArgSurface)
	}
}

func TestCompileSupportsAllTypedMemoryModes(t *testing.T) {
	tests := []struct {
		name    string
		memType string
		argType vm.ArgT
		ptrKind vm.PtrKind
		size    string
	}{
		{name: "public int64", memType: "pub_i64", argType: vm.PUB_I64, ptrKind: vm.PUB_STACK},
		{name: "public bytes", memType: "pub_bytes", argType: vm.PUB_BYTES, ptrKind: vm.PUB_HEAP, size: "4"},
		{name: "private int64", memType: "priv_i64", argType: vm.PRIV_I64, ptrKind: vm.PRIV_STACK},
		{name: "private bytes", memType: "priv_bytes", argType: vm.PRIV_BYTES, ptrKind: vm.PRIV_HEAP, size: "4"},
		{name: "isolated int64", memType: "iso_i64", argType: vm.ISO_I64, ptrKind: vm.ISOLATED_STACK},
		{name: "isolated bytes", memType: "iso_bytes", argType: vm.ISO_BYTES, ptrKind: vm.ISOLATED_HEAP, size: "4"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := "alloc value " + tt.memType
			if tt.size != "" {
				source += " " + tt.size
			}
			code, err := Compile(source + "\ndrop value\n")
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			if got := code[1].ArgType[0].Type; got != tt.argType {
				t.Fatalf("dropped value type = %v, want %v", got, tt.argType)
			}
			if got := vm.PtrKind(code[0].ArgContent[1].ArgContentInt64IfSurface); got != tt.ptrKind {
				t.Fatalf("allocated pointer kind = %v, want %v", got, tt.ptrKind)
			}
			allocation := vm.NewExecuteVM(code[:1], nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
			if err, _ := allocation.Run(); err != nil {
				t.Fatalf("Run(alloc) error = %v", err)
			}
			if got := allocation.Vars["value"].Kind; got != tt.ptrKind {
				t.Fatalf("runtime pointer kind = %v, want %v", got, tt.ptrKind)
			}
			machine := vm.NewExecuteVM(code, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
			if err, _ := machine.Run(); err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if _, exists := machine.Vars["value"]; exists {
				t.Fatal("drop left the variable allocated")
			}
		})
	}
}

func TestCompileTypesPublicAndPrivateInputs(t *testing.T) {
	source := `
input public_count pub_i64 0
input public_data pub_bytes 0
input private_count priv_i64 0
input private_data priv_bytes 0
call_rs hash__internal_0 public_count public_data private_count private_data
`
	code, err := Compile(source)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	call := code[len(code)-1]
	want := []vm.ArgT{vm.PUB_BYTES, vm.PUB_I64, vm.PUB_BYTES, vm.PRIV_I64, vm.PRIV_BYTES}
	if len(call.ArgType) != len(want) {
		t.Fatalf("call argument types = %v, want %v", call.ArgType, want)
	}
	for i, argType := range want {
		if call.ArgType[i].Type != argType {
			t.Errorf("call argument %d type = %v, want %v", i, call.ArgType[i].Type, argType)
		}
	}
}

func TestCompileRejectsUnsupportedMemoryOperationsAndControlFlow(t *testing.T) {
	tests := []struct {
		name   string
		source string
		line   int64
	}{
		{name: "private update", source: "alloc secret priv_i64\nupdate secret 1\n", line: 2},
		{name: "isolated update", source: "alloc value iso_bytes 4\nupdate value \"data\"\n", line: 2},
		{name: "private arithmetic", source: "alloc secret priv_i64\nalloc result pub_i64\nadd secret 1 result\n", line: 3},
		{name: "isolated byte comparison", source: "alloc data iso_bytes 4\nalloc result pub_i64\neq_bytes data \"data\" result\n", line: 3},
		{name: "isolated input", source: "input hidden iso_i64 0\n", line: 1},
		{name: "literal division by zero", source: "alloc result pub_i64\ndiv 12 0 result\n", line: 2},
		{name: "invalid literal condition", source: "if 2 7\n", line: 1},
		{name: "unmatched end", source: "end 7\n", line: 1},
		{name: "unmatched begin", source: "input\nbegin 7\n", line: 2},
		{name: "begin as first instruction", source: "begin 7\nend 7\n", line: 1},
		{name: "undefined jump target", source: "jmp 7\n", line: 1},
		{name: "jump before label registration", source: "input\njmp 7\nbegin 7\nend 7\n", line: 2},
		{name: "duplicate block label", source: "input\nbegin 7\nend 7\nbegin 7\nend 7\n", line: 4},
		{name: "mismatched block labels", source: "input\nbegin 7\nend 8\n", line: 3},
		{name: "nested blocks", source: "input\nbegin 7\nbegin 8\nend 8\nend 7\n", line: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Compile(tt.source)
			var compileErr *CompileError
			if !errors.As(err, &compileErr) {
				t.Fatalf("Compile() error = %v, want CompileError", err)
			}
			if compileErr.Position.Line != tt.line {
				t.Fatalf("error position = %+v, want line %d", compileErr.Position, tt.line)
			}
		})
	}
}

func TestCompileRejectsOutOfRangeIntegerLiteral(t *testing.T) {
	_, err := Compile("alloc value pub_i64\nupdate value 9223372036854775808\n")
	var compileErr *CompileError
	if !errors.As(err, &compileErr) {
		t.Fatalf("Compile() error = %v, want CompileError", err)
	}
	if compileErr.Position.Line != 2 || compileErr.Position.Col <= 0 {
		t.Fatalf("error position = %+v, want line 2 and positive column", compileErr.Position)
	}
}
