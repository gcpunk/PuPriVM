package vm

import (
	"errors"
	"testing"
)

func executeAndReplay(t *testing.T, code []Code, input PublicInput) (*VM, *VM) {
	t.Helper()

	executor := NewExecuteVM(code, nil, false, true, input, PrivateInput{}, nil)
	if err, _ := executor.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	replay := NewReplayVM(code, false, true, nil, input, PrivateInput{}, nil)
	replay.Traces = executor.Traces
	if err, _ := replay.Replay(); err != nil {
		t.Fatalf("Replay() error = %v", err)
	}
	return executor, replay
}

func TestReplayArithmeticOperations(t *testing.T) {
	tests := []struct {
		name string
		op   Op
		a    int64
		b    int64
		want int64
	}{
		{name: "add", op: OP_ADD, a: 17, b: 25, want: 42},
		{name: "subtract", op: OP_SUB, a: 17, b: 25, want: -8},
		{name: "multiply", op: OP_MUL, a: -6, b: 7, want: -42},
		{name: "divide", op: OP_DIV, a: 43, b: 6, want: 7},
		{name: "equal integers", op: OP_EQ_INT, a: 9, b: 9, want: 1},
		{name: "different integers", op: OP_EQ_INT, a: 9, b: 8, want: 0},
		{name: "greater integer", op: OP_LARGE_INT, a: 10, b: 3, want: 1},
		{name: "not greater integer", op: OP_LARGE_INT, a: 3, b: 10, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const resultName = "result"
			code := []Code{
				reliabilityCode(
					OP_ALLOC,
					[]ArgT{PUB_I64, PUB_I64, PUB_I64},
					[]bool{false, true, true},
					ArgContWrap{ArgContent: resultName},
					ArgContWrap{ArgContentInt64IfSurface: int64(PUB_STACK)},
					ArgContWrap{},
				),
				reliabilityCode(
					tt.op,
					[]ArgT{PUB_I64, PUB_I64, PUB_I64},
					[]bool{true, true, false},
					ArgContWrap{ArgContentInt64IfSurface: tt.a},
					ArgContWrap{ArgContentInt64IfSurface: tt.b},
					ArgContWrap{ArgContent: resultName},
				),
				reliabilityCode(
					OP_OUTPUT,
					[]ArgT{PUB_I64},
					[]bool{false},
					ArgContWrap{ArgContent: resultName},
				),
			}

			_, replay := executeAndReplay(t, code, PublicInput{})
			if got, ok := replay.getInt64VarPub(resultName); !ok || got != tt.want {
				t.Fatalf("replayed result = (%d, %t), want (%d, true)", got, ok, tt.want)
			}
		})
	}
}

func TestReplayByteEquality(t *testing.T) {
	for _, tt := range []struct {
		name string
		a    []byte
		b    []byte
		want int64
	}{
		{name: "equal", a: []byte("same"), b: []byte("same"), want: 1},
		{name: "different", a: []byte("left"), b: []byte("right"), want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const resultName = "result"
			code := []Code{
				reliabilityCode(
					OP_ALLOC,
					[]ArgT{PUB_I64, PUB_I64, PUB_I64},
					[]bool{false, true, true},
					ArgContWrap{ArgContent: resultName},
					ArgContWrap{ArgContentInt64IfSurface: int64(PUB_STACK)},
					ArgContWrap{},
				),
				reliabilityCode(
					OP_EQ_BYTES,
					[]ArgT{PUB_BYTES, PUB_BYTES, PUB_I64},
					[]bool{true, true, false},
					ArgContWrap{ArgContentBytesIfSurface: tt.a},
					ArgContWrap{ArgContentBytesIfSurface: tt.b},
					ArgContWrap{ArgContent: resultName},
				),
				reliabilityCode(
					OP_OUTPUT,
					[]ArgT{PUB_I64},
					[]bool{false},
					ArgContWrap{ArgContent: resultName},
				),
			}

			_, replay := executeAndReplay(t, code, PublicInput{})
			if got, ok := replay.getInt64VarPub(resultName); !ok || got != tt.want {
				t.Fatalf("replayed result = (%d, %t), want (%d, true)", got, ok, tt.want)
			}
		})
	}
}

func TestReplayFalseBranchAndBlockRecord(t *testing.T) {
	falseBranch := reliabilityCode(
		OP_IF,
		[]ArgT{PUB_I64, PUB_I64},
		[]bool{true, true},
		ArgContWrap{ArgContentInt64IfSurface: 0},
		ArgContWrap{ArgContentInt64IfSurface: 999},
	)
	input := reliabilityCode(OP_INPUT, nil, nil)
	_, replay := executeAndReplay(t, []Code{falseBranch, input}, PublicInput{})
	if replay.PC != 2 || replay.Lines != 2 {
		t.Fatalf("replay position = (pc %d, line %d), want (2, 2)", replay.PC, replay.Lines)
	}

	begin := reliabilityCode(
		OP_BEGIN,
		[]ArgT{PUB_I64},
		[]bool{true},
		ArgContWrap{ArgContentInt64IfSurface: 11},
	)
	end := reliabilityCode(
		OP_END,
		[]ArgT{PUB_I64},
		[]bool{true},
		ArgContWrap{ArgContentInt64IfSurface: 11},
	)
	code := []Code{input, begin, input, end}
	executor, _ := executeAndReplay(t, code, PublicInput{})

	trace := executor.Traces[2]
	if len(trace.BlocksChanges) != 1 {
		t.Fatalf("BEGIN trace has %d block changes, want 1", len(trace.BlocksChanges))
	}
	trace.BlocksChanges[0].Now.EndPC++
	executor.Traces[2] = trace

	replay = NewReplayVM(code, false, true, nil, PublicInput{}, PrivateInput{}, nil)
	replay.Traces = executor.Traces
	err, _ := replay.Replay()
	var mismatch *ErrBlockRecordMismatched
	if !errors.As(err, &mismatch) {
		t.Fatalf("Replay() error = %v, want ErrBlockRecordMismatched", err)
	}
}

func TestReplayRejectsMissingAndIncompleteTraces(t *testing.T) {
	code := []Code{reliabilityCode(OP_INPUT, nil, nil)}

	t.Run("missing step", func(t *testing.T) {
		replay := NewReplayVM(code, false, true, nil, PublicInput{}, PrivateInput{}, nil)
		err, _ := replay.Replay()
		if err == nil {
			t.Fatal("Replay() error = nil, want missing trace error")
		}
	})

	t.Run("incomplete initial step", func(t *testing.T) {
		replay := NewReplayVM(code, false, true, nil, PublicInput{}, PrivateInput{}, nil)
		replay.Traces[0] = TraceStep{}
		err, _ := replay.Replay()
		if err == nil {
			t.Fatal("Replay() error = nil, want incomplete initial trace error")
		}
	})

	t.Run("incomplete instruction step", func(t *testing.T) {
		replay := NewReplayVM(code, false, true, nil, PublicInput{}, PrivateInput{}, nil)
		replay.Traces[0] = TraceStep{
			Pub:  new(PubMemoryDiff),
			Priv: new(CounterMemoryDiff),
			Iso:  new(CounterMemoryDiff),
		}
		replay.Traces[1] = TraceStep{Pub: new(PubMemoryDiff), Iso: new(CounterMemoryDiff)}
		err, _ := replay.Replay()
		if err == nil {
			t.Fatal("Replay() error = nil, want incomplete instruction trace error")
		}
	})
}

func TestReplayRejectsTamperedArithmeticResult(t *testing.T) {
	const resultName = "result"
	code := []Code{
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
			[]bool{true, true, false},
			ArgContWrap{ArgContentInt64IfSurface: 20},
			ArgContWrap{ArgContentInt64IfSurface: 22},
			ArgContWrap{ArgContent: resultName},
		),
	}
	executor := NewExecuteVM(code, nil, false, true, PublicInput{}, PrivateInput{}, nil)
	if err, _ := executor.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	trace := executor.Traces[2]
	if trace.Pub == nil || len(trace.Pub.StackChanges) != 1 {
		t.Fatalf("ADD trace = %+v, want one stack change", trace.Pub)
	}
	trace.Pub.StackChanges[0].Now++
	executor.Traces[2] = trace

	replay := NewReplayVM(code, false, true, nil, PublicInput{}, PrivateInput{}, nil)
	replay.Traces = executor.Traces
	err, _ := replay.Replay()
	var arithmeticErr *ErrArithmetic
	if !errors.As(err, &arithmeticErr) {
		t.Fatalf("Replay() error = %v, want ErrArithmetic", err)
	}
}

func TestReplayRejectsTamperedComparisonResults(t *testing.T) {
	tests := []struct {
		name     string
		op       Op
		argTypes []ArgT
		aInt     int64
		bInt     int64
		aBytes   []byte
		bBytes   []byte
	}{
		{
			name:     "integer equality",
			op:       OP_EQ_INT,
			argTypes: []ArgT{PUB_I64, PUB_I64, PUB_I64},
			aInt:     3,
			bInt:     3,
		},
		{
			name:     "byte equality",
			op:       OP_EQ_BYTES,
			argTypes: []ArgT{PUB_BYTES, PUB_BYTES, PUB_I64},
			aBytes:   []byte("same"),
			bBytes:   []byte("same"),
		},
		{
			name:     "integer greater-than",
			op:       OP_LARGE_INT,
			argTypes: []ArgT{PUB_I64, PUB_I64, PUB_I64},
			aInt:     4,
			bInt:     2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const resultName = "result"
			left := ArgContWrap{ArgContentInt64IfSurface: tt.aInt}
			right := ArgContWrap{ArgContentInt64IfSurface: tt.bInt}
			if tt.op == OP_EQ_BYTES {
				left = ArgContWrap{ArgContentBytesIfSurface: tt.aBytes}
				right = ArgContWrap{ArgContentBytesIfSurface: tt.bBytes}
			}
			code := []Code{
				reliabilityCode(
					OP_ALLOC,
					[]ArgT{PUB_I64, PUB_I64, PUB_I64},
					[]bool{false, true, true},
					ArgContWrap{ArgContent: resultName},
					ArgContWrap{ArgContentInt64IfSurface: int64(PUB_STACK)},
					ArgContWrap{},
				),
				reliabilityCode(
					tt.op,
					tt.argTypes,
					[]bool{true, true, false},
					left,
					right,
					ArgContWrap{ArgContent: resultName},
				),
			}
			executor := NewExecuteVM(code, nil, false, true, PublicInput{}, PrivateInput{}, nil)
			if err, _ := executor.Run(); err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			trace := executor.Traces[2]
			trace.Pub.StackChanges[0].Now++
			executor.Traces[2] = trace

			replay := NewReplayVM(code, false, true, nil, PublicInput{}, PrivateInput{}, nil)
			replay.Traces = executor.Traces
			err, _ := replay.Replay()
			var arithmeticErr *ErrArithmetic
			if !errors.As(err, &arithmeticErr) {
				t.Fatalf("Replay() error = %v, want ErrArithmetic", err)
			}
		})
	}
}

func TestReplayWithoutTraceModeIsNoop(t *testing.T) {
	replay := NewReplayVM(nil, false, false, nil, PublicInput{}, PrivateInput{}, nil)
	if err, positions := replay.Replay(); err != nil || len(positions) != 0 {
		t.Fatalf("Replay() = (%v, %v), want (nil, empty positions)", err, positions)
	}
}
