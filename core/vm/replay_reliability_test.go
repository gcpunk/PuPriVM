package vm

import (
	"errors"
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
