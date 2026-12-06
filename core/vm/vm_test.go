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
	// this tests simply allocate one var, then update it by surface value, 
	// and check the content of the var.
	testsUpdateBySurfaceValue := []struct {
		name        string
		memType     vm.PtrKind
		size        int64
		contentIfI64 int64
		contentIfBytes []byte
		wantKind    vm.PtrKind
		wantHeapLen int
		wantContIfI64 int64
		wantContIfBytes []byte
	}{
		{
			name:     "public int64 updates to new int64",
			memType:  vm.PUB_STACK,
			contentIfI64: 42,
			wantKind: vm.PUB_STACK,
			wantContIfI64: 42,
		},
		{
			name:        "public bytes updates to new bytes",
			memType:     vm.PUB_HEAP,
			size:        4,
			contentIfBytes: []byte{1, 2, 3, 4},
			wantKind:    vm.PUB_HEAP,
			wantHeapLen: 4,
			wantContIfBytes: []byte{1, 2, 3, 4},
		},
		{
			name: "public int64 updates to new int64, should be failed",
			memType: vm.PUB_STACK,
			contentIfI64: 42,
			// we want an error &ErrUpdatePrivVarBySurface{..}
		},
		{
			name: "private bytes updates to new bytes, should be failed",
			memType:     vm.PUB_HEAP,
			size:        4,
			contentIfBytes: []byte{1, 2, 3, 4},
			// we want an error &ErrUpdatePrivVarBySurface{..}
		},
		{
			name: "isolated int64 updates to new int64, should be failed",
			memType: vm.ISOLATED_STACK,
			contentIfI64: 42,
			// we want &ErrIsolationMemInaccessible{..}
		},
		{
			name: "isolated bytes updates to new bytes, should be failed",
			memType: vm.ISOLATED_HEAP,
			size: 4,
			contentIfBytes: []byte{1, 2, 3, 4},
			// we want &ErrIsolationMemInaccessible{..}
		},
	}

	// this testCase should alloc 2 var first, then update one of it, 
	// and then update another var by the first.
	// then check the content of the second var, it should be the same as the first var.
	testsUpdateByVar := []struct {
		name        string
		memType     vm.PtrKind
		size        int64
		contentIfI64 int64
		contentIfBytes []byte
		wantKind    vm.PtrKind
		wantHeapLen int
		wantContIfI64 int64
		wantContIfBytes []byte
	}{
		{
			name: "public int64 updates by int64 var",
			memType: vm.PUB_STACK,
			contentIfI64: 42,
			wantKind: vm.PUB_STACK,
			wantContIfI64: 42,
		},
		{
			name: "public bytes updates by bytes var",
			memType: vm.PUB_HEAP,
			size: 4,
			contentIfBytes: []byte{1, 2, 3, 4},
			wantKind: vm.PUB_HEAP,
			wantHeapLen: 4,
			wantContIfBytes: []byte{1, 2, 3, 4},
		},
		// because the first test has inidicated that private and isolated 
		// memory cannot be updated, so we don't need to test them here.
	}

	t.Run("UpdateBySurfaceValue", func(t *testing.T){
		for _, testsUpdateBySurfaceValue := range testsUpdateBySurfaceValue {
			t.Run(testsUpdateBySurfaceValue.name, func(t *testing.T) {
				// alloc the var
				
			})
		}
	})

	t.Run("UpdateByVar", func(t *testing.T){
		
	})
}

// todo: 代码无法继续编写，原因：VM 应该支持动态注入内存
func AllocForTestUpdatePrepare(t *testing.T, machine *vm.VM, memType vm.PtrKind, size int64) (string, vm.Ptr) {
	t.Helper()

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
			{ArgContentInt64IfSurface: int64(memType)},
			{ArgContentInt64IfSurface: size},
		},
	}

	ptr, ok := machine.Vars[varName]
	if !ok {
		t.Fatal("allocated variable is missing")
	}
}