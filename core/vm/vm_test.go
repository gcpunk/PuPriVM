package vm_test

import (
	"axe-cr/core/config"
	"axe-cr/core/vm"
	"bytes"
	"errors"
	"os"
	"testing"
)

func testNewExecVM(t *testing.T,
	codeForEachInstance []vm.Code,
	pubInOnlyForSpecialUse vm.PublicInput,
	privInOnlyForSpecialUse vm.PrivateInput,
	privInExprOnlyForSpecialUse []vm.PrivateInputExpr,
	funcsOnlyNeed map[string]config.FunctionMeta,
	exeDir string,
	verifyMode string,
) *vm.VM {
	t.Helper()

	wkdir, err := os.Getwd()
	if err != nil {
		panic(err)
	}

	env := vm.NewEnvironment(funcsOnlyNeed, exeDir, wkdir, verifyMode)

	return vm.NewExecuteVM(codeForEachInstance, env, true, false, pubInOnlyForSpecialUse, privInOnlyForSpecialUse, privInExprOnlyForSpecialUse)
}

func TestALLOC(t *testing.T) {
	tests := []struct {
		name        string
		memType     vm.PtrKind
		size        int64
		wantKind    vm.PtrKind
		wantHeapLen int
	}{
		{
			name:     "public int64 allocates stack",
			memType:  vm.PUB_STACK,
			wantKind: vm.PUB_STACK,
		},
		{
			name:        "public bytes allocates heap",
			memType:     vm.PUB_HEAP,
			size:        4,
			wantKind:    vm.PUB_HEAP,
			wantHeapLen: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const varName = "allocated"
			code := vm.Code{
				OpCode: vm.OpWrap{Code: vm.OP_ALLOC},
				ArgType: []vm.ArgTypeWrap{
					{Type: vm.PUB_I64},
					{Type: vm.PUB_I64},
					{Type: vm.PUB_I64},
				},
				IsArgSurface: []vm.IsSurfaceWrap{
					{IsSurface: false},
					{IsSurface: true},
					{IsSurface: true},
				},
				ArgContent: []vm.ArgContWrap{
					{ArgContent: varName},
					{ArgContentInt64IfSurface: int64(tt.memType)},
					{ArgContentInt64IfSurface: tt.size},
				},
			}
			machine := vm.NewExecuteVM([]vm.Code{code}, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
			if err, _ := machine.Run(); err != nil {
				t.Fatalf("Run() error = %v", err)
			}

			ptr, ok := machine.Vars[varName]
			if !ok {
				t.Fatal("allocated variable is missing")
			}
			if ptr.Kind != tt.wantKind {
				t.Fatalf("pointer kind = %v, want %v", ptr.Kind, tt.wantKind)
			}
			switch tt.wantKind {
			case vm.PUB_STACK:
				if got, ok := machine.Mem.Stack[ptr.Pointer]; !ok || got != 0 {
					t.Fatalf("stack allocation = (%d, %t), want (0, true)", got, ok)
				}
			case vm.PUB_HEAP:
				if got, ok := machine.Mem.Heap[ptr.Pointer]; !ok || len(got) != tt.wantHeapLen {
					t.Fatalf("heap allocation length = (%d, %t), want (%d, true)", len(got), ok, tt.wantHeapLen)
				}
			}
		})
	}
}

func TestUPDATE(t *testing.T) {
	testsUpdateBySurfaceValue := []struct {
		name           string
		memType        vm.PtrKind
		size           int64
		contentIfI64   int64
		contentIfBytes []byte
		wantError      error
	}{
		{
			name:         "public int64 updates to new int64",
			memType:      vm.PUB_STACK,
			contentIfI64: 42,
		},
		{
			name:           "public bytes updates to new bytes",
			memType:        vm.PUB_HEAP,
			size:           4,
			contentIfBytes: []byte{1, 2, 3, 4},
		},
		{
			name:         "private int64 updates to new int64, should be failed",
			memType:      vm.PRIV_STACK,
			contentIfI64: 42,
			wantError:    &vm.ErrUpdatePrivVarBySurface{},
		},
		{
			name:           "private bytes updates to new bytes, should be failed",
			memType:        vm.PRIV_HEAP,
			size:           4,
			contentIfBytes: []byte{1, 2, 3, 4},
			wantError:      &vm.ErrUpdatePrivVarBySurface{},
		},
		{
			name:         "isolated int64 updates to new int64, should be failed",
			memType:      vm.ISOLATED_STACK,
			contentIfI64: 42,
			wantError:    &vm.ErrIsolationMemInaccessible{},
		},
		{
			name:           "isolated bytes updates to new bytes, should be failed",
			memType:        vm.ISOLATED_HEAP,
			size:           4,
			contentIfBytes: []byte{1, 2, 3, 4},
			wantError:      &vm.ErrIsolationMemInaccessible{},
		},
	}

	testsUpdateByVar := []struct {
		name           string
		memType        vm.PtrKind
		size           int64
		contentIfI64   int64
		contentIfBytes []byte
	}{
		{
			name:         "public int64 updates by int64 var",
			memType:      vm.PUB_STACK,
			contentIfI64: 42,
		},
		{
			name:           "public bytes updates by bytes var",
			memType:        vm.PUB_HEAP,
			size:           4,
			contentIfBytes: []byte{1, 2, 3, 4},
		},
	}

	t.Run("UpdateBySurfaceValue", func(t *testing.T) {
		for _, tt := range testsUpdateBySurfaceValue {
			t.Run(tt.name, func(t *testing.T) {
				machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
				const name = "allocated"
				ptr := allocTestVariable(t, machine, name, tt.memType, tt.size)
				argType := argTypeForMem(tt.memType)
				code := vm.Code{
					OpCode:       vm.OpWrap{Code: vm.OP_UPDATE},
					ArgType:      []vm.ArgTypeWrap{{Type: argType}, {Type: argType}},
					IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: false}, {IsSurface: true}},
					ArgContent: []vm.ArgContWrap{
						{ArgContent: name},
						{ArgContentInt64IfSurface: tt.contentIfI64, ArgContentBytesIfSurface: tt.contentIfBytes},
					},
				}
				err := runInjectedCode(machine, code)
				if tt.wantError != nil {
					if err == nil {
						t.Fatal("Run(UPDATE) error = nil, want failure")
					}
					switch tt.wantError.(type) {
					case *vm.ErrUpdatePrivVarBySurface:
						var got *vm.ErrUpdatePrivVarBySurface
						if !errors.As(err, &got) {
							t.Fatalf("Run(UPDATE) error = %T (%v), want ErrUpdatePrivVarBySurface", err, err)
						}
					case *vm.ErrIsolationMemInaccessible:
						var got *vm.ErrIsolationMemInaccessible
						if !errors.As(err, &got) {
							t.Fatalf("Run(UPDATE) error = %T (%v), want ErrIsolationMemInaccessible", err, err)
						}
					}
					return
				}
				if err != nil {
					t.Fatalf("Run(UPDATE) error = %v", err)
				}
				switch tt.memType {
				case vm.PUB_STACK:
					if got, ok := machine.Mem.Stack[ptr.Pointer]; !ok || got != tt.contentIfI64 {
						t.Fatalf("updated stack value = (%d, %t), want (%d, true)", got, ok, tt.contentIfI64)
					}
				case vm.PUB_HEAP:
					got, ok := machine.Mem.Heap[ptr.Pointer]
					if !ok || !bytes.Equal(got, tt.contentIfBytes) {
						t.Fatalf("updated heap value = (%v, %t), want (%v, true)", got, ok, tt.contentIfBytes)
					}
				}
			})
		}
	})

	t.Run("UpdateByVar", func(t *testing.T) {
		for _, tt := range testsUpdateByVar {
			t.Run(tt.name, func(t *testing.T) {
				machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
				const targetName = "allocated"
				targetPtr := allocTestVariable(t, machine, targetName, tt.memType, tt.size)
				sourceName := "source"
				sourcePtr := allocTestVariable(t, machine, sourceName, tt.memType, tt.size)
				sourceType := argTypeForMem(tt.memType)
				initSource := vm.Code{
					OpCode:       vm.OpWrap{Code: vm.OP_UPDATE},
					ArgType:      []vm.ArgTypeWrap{{Type: sourceType}, {Type: sourceType}},
					IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: false}, {IsSurface: true}},
					ArgContent: []vm.ArgContWrap{
						{ArgContent: sourceName},
						{ArgContentInt64IfSurface: tt.contentIfI64, ArgContentBytesIfSurface: tt.contentIfBytes},
					},
				}
				if err := runInjectedCode(machine, initSource); err != nil {
					t.Fatalf("Run(UPDATE source) error = %v", err)
				}
				copyValue := vm.Code{
					OpCode:       vm.OpWrap{Code: vm.OP_UPDATE},
					ArgType:      []vm.ArgTypeWrap{{Type: sourceType}, {Type: sourceType}},
					IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: false}, {IsSurface: false}},
					ArgContent:   []vm.ArgContWrap{{ArgContent: targetName}, {ArgContent: sourceName}},
				}
				if err := runInjectedCode(machine, copyValue); err != nil {
					t.Fatalf("Run(UPDATE by variable) error = %v", err)
				}
				if tt.memType == vm.PUB_STACK {
					if got, ok := machine.Mem.Stack[targetPtr.Pointer]; !ok || got != tt.contentIfI64 {
						t.Fatalf("updated stack value = (%d, %t), want (%d, true)", got, ok, tt.contentIfI64)
					}
				} else {
					got, ok := machine.Mem.Heap[targetPtr.Pointer]
					if !ok || !bytes.Equal(got, tt.contentIfBytes) {
						t.Fatalf("updated heap value = (%v, %t), want (%v, true)", got, ok, tt.contentIfBytes)
					}
					if sourcePtr.Pointer == targetPtr.Pointer {
						t.Fatal("source and target unexpectedly share a heap pointer")
					}
				}
			})
		}
	})
}

func runInjectedCode(machine *vm.VM, code ...vm.Code) error {
	machine.DynamicInjectCode(code)
	machine.PC = 0
	err, _ := machine.Run()
	return err
}

func allocTestVariable(t *testing.T, machine *vm.VM, name string, memType vm.PtrKind, size int64) vm.Ptr {
	t.Helper()
	code := vm.Code{
		OpCode:       vm.OpWrap{Code: vm.OP_ALLOC},
		ArgType:      []vm.ArgTypeWrap{{Type: vm.PUB_I64}, {Type: vm.PUB_I64}, {Type: vm.PUB_I64}},
		IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: false}, {IsSurface: true}, {IsSurface: true}},
		ArgContent: []vm.ArgContWrap{
			{ArgContent: name},
			{ArgContentInt64IfSurface: int64(memType)},
			{ArgContentInt64IfSurface: size},
		},
	}
	if err := runInjectedCode(machine, code); err != nil {
		t.Fatalf("Run(ALLOC %q) error = %v", name, err)
	}
	ptr, ok := machine.Vars[name]
	if !ok {
		t.Fatalf("allocated variable %q is missing", name)
	}
	return ptr
}

func argTypeForMem(memType vm.PtrKind) vm.ArgT {
	switch memType {
	case vm.PUB_STACK:
		return vm.PUB_I64
	case vm.PUB_HEAP:
		return vm.PUB_BYTES
	case vm.PRIV_STACK:
		return vm.PRIV_I64
	case vm.PRIV_HEAP:
		return vm.PRIV_BYTES
	case vm.ISOLATED_STACK:
		return vm.ISO_I64
	default:
		return vm.ISO_BYTES
	}
}

func arithmeticTestCode(op vm.Op, a, b int64, resultName string) vm.Code {
	return vm.Code{
		OpCode:       vm.OpWrap{Code: op},
		ArgType:      []vm.ArgTypeWrap{{Type: vm.PUB_I64}, {Type: vm.PUB_I64}, {Type: vm.PUB_I64}},
		IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: true}, {IsSurface: true}, {IsSurface: false}},
		ArgContent: []vm.ArgContWrap{
			{ArgContentInt64IfSurface: a},
			{ArgContentInt64IfSurface: b},
			{ArgContent: resultName},
		},
	}
}

func TestDROP(t *testing.T) {
	machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
	const name = "allocated"
	ptr := allocTestVariable(t, machine, name, vm.PUB_STACK, 0)
	drop := vm.Code{
		OpCode:       vm.OpWrap{Code: vm.OP_DROP},
		ArgType:      []vm.ArgTypeWrap{{Type: vm.PUB_I64}},
		IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: false}},
		ArgContent:   []vm.ArgContWrap{{ArgContent: name}},
	}
	if err := runInjectedCode(machine, drop); err != nil {
		t.Fatalf("Run(DROP) error = %v", err)
	}
	if _, ok := machine.Vars[name]; ok {
		t.Fatal("dropped variable remains in the variable table")
	}
	if _, ok := machine.Mem.Stack[ptr.Pointer]; ok {
		t.Fatal("dropped stack allocation remains in memory")
	}
	if err := runInjectedCode(machine, drop); err == nil {
		t.Fatal("Run(DROP missing variable) error = nil, want failure")
	} else {
		var got *vm.ErrVarDrop
		if !errors.As(err, &got) {
			t.Fatalf("Run(DROP missing variable) error = %T (%v), want ErrVarDrop", err, err)
		}
	}
}

func TestADD(t *testing.T) {
	machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
	const name = "allocated"
	ptr := allocTestVariable(t, machine, name, vm.PUB_STACK, 0)
	if err := runInjectedCode(machine, arithmeticTestCode(vm.OP_ADD, 17, 25, name)); err != nil {
		t.Fatalf("Run(ADD) error = %v", err)
	}
	if got := machine.Mem.Stack[ptr.Pointer]; got != 42 {
		t.Fatalf("ADD result = %d, want 42", got)
	}
	missingResult := arithmeticTestCode(vm.OP_ADD, 17, 25, "missing")
	if err := runInjectedCode(machine, missingResult); err == nil {
		t.Fatal("Run(ADD missing result) error = nil, want failure")
	} else {
		var got *vm.ErrVarNotFound
		if !errors.As(err, &got) {
			t.Fatalf("Run(ADD missing result) error = %T (%v), want ErrVarNotFound", err, err)
		}
	}
}

func TestMIN(t *testing.T) {
	machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
	const name = "allocated"
	ptr := allocTestVariable(t, machine, name, vm.PUB_STACK, 0)
	if err := runInjectedCode(machine, arithmeticTestCode(vm.OP_SUB, 17, 25, name)); err != nil {
		t.Fatalf("Run(SUB) error = %v", err)
	}
	if got := machine.Mem.Stack[ptr.Pointer]; got != -8 {
		t.Fatalf("SUB result = %d, want -8", got)
	}
}

func TestMUL(t *testing.T) {
	machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
	const name = "allocated"
	ptr := allocTestVariable(t, machine, name, vm.PUB_STACK, 0)
	if err := runInjectedCode(machine, arithmeticTestCode(vm.OP_MUL, -6, 7, name)); err != nil {
		t.Fatalf("Run(MUL) error = %v", err)
	}
	if got := machine.Mem.Stack[ptr.Pointer]; got != -42 {
		t.Fatalf("MUL result = %d, want -42", got)
	}
}

func TestDIV(t *testing.T) {
	machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
	const name = "allocated"
	ptr := allocTestVariable(t, machine, name, vm.PUB_STACK, 0)
	if err := runInjectedCode(machine, arithmeticTestCode(vm.OP_DIV, 43, 6, name)); err != nil {
		t.Fatalf("Run(DIV) error = %v", err)
	}
	if got := machine.Mem.Stack[ptr.Pointer]; got != 7 {
		t.Fatalf("DIV result = %d, want 7", got)
	}
	err := runInjectedCode(machine, arithmeticTestCode(vm.OP_DIV, 43, 0, name))
	var arithmeticErr *vm.ErrArithmetic
	if !errors.As(err, &arithmeticErr) {
		t.Fatalf("Run(DIV by zero) error = %v, want ErrArithmetic", err)
	}
	if got := machine.Mem.Stack[ptr.Pointer]; got != 7 {
		t.Fatalf("DIV by zero changed result to %d, want 7", got)
	}
}

func TestEQBYTES(t *testing.T) {
	for _, tt := range []struct {
		name string
		a    []byte
		b    []byte
		want int64
	}{
		{name: "equal", a: []byte{1, 2}, b: []byte{1, 2}, want: 1},
		{name: "different", a: []byte{1, 2}, b: []byte{2, 1}, want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
			const name = "allocated"
			ptr := allocTestVariable(t, machine, name, vm.PUB_STACK, 0)
			code := vm.Code{
				OpCode:       vm.OpWrap{Code: vm.OP_EQ_BYTES},
				ArgType:      []vm.ArgTypeWrap{{Type: vm.PUB_BYTES}, {Type: vm.PUB_BYTES}, {Type: vm.PUB_I64}},
				IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: true}, {IsSurface: true}, {IsSurface: false}},
				ArgContent: []vm.ArgContWrap{
					{ArgContentBytesIfSurface: tt.a},
					{ArgContentBytesIfSurface: tt.b},
					{ArgContent: name},
				},
			}
			if err := runInjectedCode(machine, code); err != nil {
				t.Fatalf("Run(EQ_BYTES) error = %v", err)
			}
			if got := machine.Mem.Stack[ptr.Pointer]; got != tt.want {
				t.Fatalf("EQ_BYTES result = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestEQINTS(t *testing.T) {
	for _, tt := range []struct {
		a, b int64
		want int64
	}{{a: 9, b: 9, want: 1}, {a: 9, b: 8, want: 0}} {
		machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
		const name = "allocated"
		ptr := allocTestVariable(t, machine, name, vm.PUB_STACK, 0)
		if err := runInjectedCode(machine, arithmeticTestCode(vm.OP_EQ_INT, tt.a, tt.b, name)); err != nil {
			t.Fatalf("Run(EQ_INT) error = %v", err)
		}
		if got := machine.Mem.Stack[ptr.Pointer]; got != tt.want {
			t.Fatalf("EQ_INT(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestLARGEINT(t *testing.T) {
	for _, tt := range []struct {
		a, b int64
		want int64
	}{{a: 10, b: 3, want: 1}, {a: 3, b: 10, want: 0}, {a: 5, b: 5, want: 0}} {
		machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
		const name = "allocated"
		ptr := allocTestVariable(t, machine, name, vm.PUB_STACK, 0)
		if err := runInjectedCode(machine, arithmeticTestCode(vm.OP_LARGE_INT, tt.a, tt.b, name)); err != nil {
			t.Fatalf("Run(LARGE_INT) error = %v", err)
		}
		if got := machine.Mem.Stack[ptr.Pointer]; got != tt.want {
			t.Fatalf("LARGE_INT(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestJMP(t *testing.T) {
	machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
	machine.Blocks[7] = vm.Block{BeginPC: 2, EndPC: 4}
	jump := vm.Code{
		OpCode:       vm.OpWrap{Code: vm.OP_JMP},
		ArgType:      []vm.ArgTypeWrap{{Type: vm.PUB_I64}},
		IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: true}},
		ArgContent:   []vm.ArgContWrap{{ArgContentInt64IfSurface: 7}},
	}
	if err := runInjectedCode(machine, jump); err != nil {
		t.Fatalf("Run(JMP) error = %v", err)
	}
	if machine.PC != 2 {
		t.Fatalf("PC after JMP = %d, want 2", machine.PC)
	}
	jump.ArgContent[0].ArgContentInt64IfSurface = 99
	err := runInjectedCode(machine, jump)
	var missingLabel *vm.ErrLabelNotFound
	if !errors.As(err, &missingLabel) {
		t.Fatalf("Run(JMP missing label) error = %v, want ErrLabelNotFound", err)
	}
}

func TestIF(t *testing.T) {
	makeIf := func(condition, label int64) vm.Code {
		return vm.Code{
			OpCode:       vm.OpWrap{Code: vm.OP_IF},
			ArgType:      []vm.ArgTypeWrap{{Type: vm.PUB_I64}, {Type: vm.PUB_I64}},
			IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: true}, {IsSurface: true}},
			ArgContent: []vm.ArgContWrap{
				{ArgContentInt64IfSurface: condition},
				{ArgContentInt64IfSurface: label},
			},
		}
	}
	machine := vm.NewExecuteVM(nil, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
	if err := runInjectedCode(machine, makeIf(0, 100)); err != nil {
		t.Fatalf("Run(IF false) should not resolve target label: %v", err)
	}
	if machine.PC != 1 {
		t.Fatalf("PC after false IF = %d, want 1", machine.PC)
	}
	machine.Blocks[7] = vm.Block{BeginPC: 3, EndPC: 5}
	if err := runInjectedCode(machine, makeIf(1, 7)); err != nil {
		t.Fatalf("Run(IF true) error = %v", err)
	}
	if machine.PC != 3 {
		t.Fatalf("PC after true IF = %d, want 3", machine.PC)
	}
	err := runInjectedCode(machine, makeIf(2, 7))
	var invalidCondition *vm.ErrIfConditionIsNotBoolInt64
	if !errors.As(err, &invalidCondition) {
		t.Fatalf("Run(IF invalid condition) error = %v, want ErrIfConditionIsNotBoolInt64", err)
	}
	err = runInjectedCode(machine, makeIf(1, 99))
	var missingLabel *vm.ErrLabelNotFound
	if !errors.As(err, &missingLabel) {
		t.Fatalf("Run(IF missing label) error = %v, want ErrLabelNotFound", err)
	}
}

func TestBEGIN(t *testing.T) {
	begin := vm.Code{
		OpCode:       vm.OpWrap{Code: vm.OP_BEGIN},
		ArgType:      []vm.ArgTypeWrap{{Type: vm.PUB_I64}},
		IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: true}},
		ArgContent:   []vm.ArgContWrap{{ArgContentInt64IfSurface: 11}},
	}
	end := vm.Code{
		OpCode:       vm.OpWrap{Code: vm.OP_END},
		ArgType:      []vm.ArgTypeWrap{{Type: vm.PUB_I64}},
		IsArgSurface: []vm.IsSurfaceWrap{{IsSurface: true}},
		ArgContent:   []vm.ArgContWrap{{ArgContentInt64IfSurface: 11}},
	}
	codes := []vm.Code{
		{OpCode: vm.OpWrap{Code: vm.OP_ALLOC}},
		begin,
		{OpCode: vm.OpWrap{Code: vm.OP_DROP}},
		end,
	}
	machine := vm.NewExecuteVM(codes, nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
	machine.PC = 1
	if err, _ := machine.Run(); err != nil {
		t.Fatalf("Run(BEGIN) error = %v", err)
	}
	if got, want := machine.Blocks[11], (vm.Block{BeginPC: 0, EndPC: 2}); got != want {
		t.Fatalf("block 11 = %+v, want %+v", got, want)
	}
	if machine.PC != 4 {
		t.Fatalf("PC after BEGIN = %d, want 4 (instruction after END)", machine.PC)
	}

	unclosed := vm.NewExecuteVM(codes[:3], nil, false, false, vm.PublicInput{}, vm.PrivateInput{}, nil)
	unclosed.PC = 1
	err, _ := unclosed.Run()
	var notClosed *vm.ErrBlockNotClosed
	if !errors.As(err, &notClosed) {
		t.Fatalf("Run(BEGIN without matching END) error = %v, want ErrBlockNotClosed", err)
	}
}
