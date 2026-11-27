package vm_test

import (
	"axe-cr/core/config"
	"axe-cr/core/vm"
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
	tests := []struct{
		name string
		
	}
}
