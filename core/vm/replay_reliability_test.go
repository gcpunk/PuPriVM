package vm

import (
	"axe-cr/core/config"
	"axe-cr/core/execute"
	"errors"
	"sync"
	"testing"
)

func reliabilityCode(op Op, argTypes []ArgT, surfaces []bool, contents ...ArgContWrap) Code {
	code := Code{
		OpCode: OpWrap{Code: op},
	}
	for _, argType := range argTypes {
		code.ArgType = append(code.ArgType, ArgTypeWrap{Type: argType})
	}
	for _, surface := range surfaces {
		code.IsArgSurface = append(code.IsArgSurface, IsSurfaceWrap{IsSurface: surface})
	}
	code.ArgContent = contents
	return code
}

func TestReplayReconstructsAllocatedMemoryAndInputs(t *testing.T) {
	inputName := INTERNAL_PUB_VAR_IN_SIGN + "0"
	resultName := "result"
	codes := []Code{
		reliabilityCode(
			OP_ALLOC,
			[]ArgT{PUB_I64, PUB_I64, PUB_I64},
			[]bool{false, true, true},
			ArgContWrap{ArgContent: resultName},
			ArgContWrap{ArgContentInt64IfSurface: int64(PUB_STACK)},
			ArgContWrap{},
		),
		reliabilityCode(
			OP_ADD,
			[]ArgT{PUB_I64, PUB_I64, PUB_I64},
			[]bool{false, true, false},
			ArgContWrap{ArgContent: inputName},
			ArgContWrap{ArgContentInt64IfSurface: 2},
			ArgContWrap{ArgContent: resultName},
		),
		reliabilityCode(
			OP_OUTPUT,
			[]ArgT{PUB_I64},
			[]bool{false},
			ArgContWrap{ArgContent: resultName},
		),
	}

	executor := NewExecuteVM(codes, nil, false, true, PublicInput{Int64: []int64{40}}, PrivateInput{}, nil)
	if err, _ := executor.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	replay := NewReplayVM(codes, false, true, nil, PublicInput{Int64: []int64{40}}, PrivateInput{}, nil)
	replay.Traces = executor.Traces
	if err, _ := replay.Replay(); err != nil {
		t.Fatalf("Replay() error = %v", err)
	}
}

func TestReplayAcceptsMatchingByteOutputAndRejectsMismatch(t *testing.T) {
	inputName := INTERNAL_PUB_VAR_IN_SIGN + "0"
	codes := []Code{
		reliabilityCode(
			OP_OUTPUT,
			[]ArgT{PUB_BYTES},
			[]bool{false},
			ArgContWrap{ArgContent: inputName},
		),
	}
	input := PublicInput{Bytes: [][]byte{[]byte("expected")}}
	executor := NewExecuteVM(codes, nil, false, true, input, PrivateInput{}, nil)
	if err, _ := executor.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	replay := NewReplayVM(codes, false, true, nil, input, PrivateInput{}, nil)
	replay.Traces = executor.Traces
	if err, _ := replay.Replay(); err != nil {
		t.Fatalf("Replay() matching output error = %v", err)
	}

	trace := executor.Traces[1]
	if len(trace.Iso.HeapChanges) != 1 {
		t.Fatalf("output trace has %d isolated heap changes, want 1", len(trace.Iso.HeapChanges))
	}
	trace.Iso.HeapChanges[0].Now = []byte("tampered")
	executor.Traces[1] = trace

	replay = NewReplayVM(codes, false, true, nil, input, PrivateInput{}, nil)
	replay.Traces = executor.Traces
	err, _ := replay.Replay()
	if err == nil {
		t.Fatal("Replay() accepted a mismatched byte output")
	}
	var mismatch *ErrActualAndOriginOutputMismatchedBytes
	if !errors.As(err, &mismatch) {
		t.Fatalf("Replay() error = %v, want output mismatch", err)
	}
}

func TestMemoryAllocationsAreIndependentAcrossConcurrentVMs(t *testing.T) {
	const vmCount = 24
	errs := make(chan error, vmCount)
	addresses := make(chan [2]int64, vmCount)
	var wg sync.WaitGroup

	for i := 0; i < vmCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes := []Code{
				reliabilityCode(
					OP_ALLOC,
					[]ArgT{PUB_I64, PUB_I64, PUB_I64},
					[]bool{false, true, true},
					ArgContWrap{ArgContent: "first"},
					ArgContWrap{ArgContentInt64IfSurface: int64(PUB_STACK)},
					ArgContWrap{},
				),
				reliabilityCode(
					OP_ALLOC,
					[]ArgT{PUB_I64, PUB_I64, PUB_I64},
					[]bool{false, true, true},
					ArgContWrap{ArgContent: "second"},
					ArgContWrap{ArgContentInt64IfSurface: int64(PUB_STACK)},
					ArgContWrap{},
				),
			}
			machine := NewExecuteVM(codes, nil, false, true, PublicInput{}, PrivateInput{}, nil)
			if err, _ := machine.Run(); err != nil {
				errs <- err
				return
			}
			addresses <- [2]int64{
				machine.Vars["first"].Pointer,
				machine.Vars["second"].Pointer,
			}
		}()
	}

	wg.Wait()
	close(errs)
	close(addresses)
	for err := range errs {
		t.Error(err)
	}
	seen := make(map[int64]struct{}, vmCount*2)
	for pair := range addresses {
		for _, addr := range pair {
			if _, exists := seen[addr]; exists {
				t.Errorf("duplicate stack address %d across concurrent VMs", addr)
			}
			seen[addr] = struct{}{}
		}
	}
}

func TestValidateInstructionRejectsWrappedAllocationType(t *testing.T) {
	code := reliabilityCode(
		OP_ALLOC,
		[]ArgT{PUB_I64, PUB_I64, PUB_I64},
		[]bool{false, true, true},
		ArgContWrap{ArgContent: "allocated"},
		ArgContWrap{ArgContentInt64IfSurface: 256},
		ArgContWrap{},
	)

	if err, _ := validateInstruction(code); err == nil {
		t.Fatal("validateInstruction() accepted an out-of-range allocation type")
	}
}

func TestEnvironmentLoadsFunctionMetadataAndRejectsMissingResults(t *testing.T) {
	env := NewEnvironment(
		map[string]config.FunctionMeta{
			"example": {ReqInput: []string{"I64"}},
		},
		"",
		t.TempDir(),
		"core",
	)
	if meta := env.Funcs["example"]; meta == nil || len(meta.ReqInput) != 1 || meta.ReqInput[0] != "I64" {
		t.Fatalf("function metadata = %v, want configured input signature", meta)
	}

	called := false
	env.CallRS = func(string, map[int]int64, map[int][]byte, int8) (*execute.RsSp1Result, error) {
		called = true
		return nil, nil
	}
	codes := []Code{
		reliabilityCode(
			OP_ALLOC,
			[]ArgT{PUB_I64, PUB_I64, PUB_I64},
			[]bool{false, true, true},
			ArgContWrap{ArgContent: "input"},
			ArgContWrap{ArgContentInt64IfSurface: int64(PUB_STACK)},
			ArgContWrap{},
		),
		reliabilityCode(
			OP_CALL_RS,
			[]ArgT{PUB_BYTES, PUB_I64},
			[]bool{true, false},
			ArgContWrap{ArgContentBytesIfSurface: []byte("example__internal_0")},
			ArgContWrap{ArgContent: "input"},
		),
	}
	machine := NewExecuteVM(codes, env, false, false, PublicInput{}, PrivateInput{}, nil)
	err, _ := machine.Run()
	var callErr *ErrCallFunctionFailed
	if !called || !errors.As(err, &callErr) {
		t.Fatalf("Run() error = %v, callback called = %t; want missing-result error", err, called)
	}
}
