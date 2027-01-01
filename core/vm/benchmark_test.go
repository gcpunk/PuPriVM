package vm

import "testing"

type vmBenchmarkCase struct {
	code         []Code
	input        PublicInput
	instructions int
	jumpBlock    bool
}

func vmBenchmarkCases() map[string]vmBenchmarkCase {
	alloc := reliabilityCode(
		OP_ALLOC,
		[]ArgT{PUB_I64, PUB_I64, PUB_I64},
		[]bool{false, true, true},
		ArgContWrap{ArgContent: "result"},
		ArgContWrap{ArgContentInt64IfSurface: int64(PUB_STACK)},
		ArgContWrap{},
	)
	update := reliabilityCode(
		OP_UPDATE,
		[]ArgT{PUB_I64, PUB_I64},
		[]bool{false, true},
		ArgContWrap{ArgContent: "result"},
		ArgContWrap{ArgContentInt64IfSurface: 42},
	)
	drop := reliabilityCode(
		OP_DROP,
		[]ArgT{PUB_I64},
		[]bool{false},
		ArgContWrap{ArgContent: "result"},
	)
	output := reliabilityCode(
		OP_OUTPUT,
		[]ArgT{PUB_I64},
		[]bool{false},
		ArgContWrap{ArgContent: "result"},
	)
	arithmetic := func(op Op) Code {
		return reliabilityCode(
			op,
			[]ArgT{PUB_I64, PUB_I64, PUB_I64},
			[]bool{true, true, false},
			ArgContWrap{ArgContentInt64IfSurface: 17},
			ArgContWrap{ArgContentInt64IfSurface: 25},
			ArgContWrap{ArgContent: "result"},
		)
	}
	input := reliabilityCode(OP_INPUT, nil, nil)

	cases := map[string]vmBenchmarkCase{
		"input": {
			code:         []Code{input},
			input:        PublicInput{Int64: []int64{42}, Bytes: [][]byte{[]byte("benchmark")}},
			instructions: 1,
		},
		"alloc": {
			code:         []Code{alloc},
			instructions: 1,
		},
		"update": {
			code:         []Code{alloc, update},
			instructions: 2,
		},
		"drop": {
			code:         []Code{alloc, drop},
			instructions: 2,
		},
		"add": {
			code:         []Code{alloc, arithmetic(OP_ADD)},
			instructions: 2,
		},
		"subtract": {
			code:         []Code{alloc, arithmetic(OP_SUB)},
			instructions: 2,
		},
		"multiply": {
			code:         []Code{alloc, arithmetic(OP_MUL)},
			instructions: 2,
		},
		"divide": {
			code:         []Code{alloc, arithmetic(OP_DIV)},
			instructions: 2,
		},
		"integer-equality": {
			code:         []Code{alloc, arithmetic(OP_EQ_INT)},
			instructions: 2,
		},
		"integer-greater-than": {
			code:         []Code{alloc, arithmetic(OP_LARGE_INT)},
			instructions: 2,
		},
		"byte-equality": {
			code: []Code{
				alloc,
				reliabilityCode(
					OP_EQ_BYTES,
					[]ArgT{PUB_BYTES, PUB_BYTES, PUB_I64},
					[]bool{true, true, false},
					ArgContWrap{ArgContentBytesIfSurface: []byte("benchmark")},
					ArgContWrap{ArgContentBytesIfSurface: []byte("benchmark")},
					ArgContWrap{ArgContent: "result"},
				),
			},
			instructions: 2,
		},
		"output": {
			code:         []Code{alloc, arithmetic(OP_ADD), output},
			instructions: 3,
		},
		"conditional-false": {
			code: []Code{
				reliabilityCode(
					OP_IF,
					[]ArgT{PUB_I64, PUB_I64},
					[]bool{true, true},
					ArgContWrap{ArgContentInt64IfSurface: 0},
					ArgContWrap{ArgContentInt64IfSurface: 42},
				),
				input,
			},
			instructions: 2,
		},
		"block": {
			code: []Code{
				input,
				reliabilityCode(
					OP_BEGIN,
					[]ArgT{PUB_I64},
					[]bool{true},
					ArgContWrap{ArgContentInt64IfSurface: 42},
				),
				input,
				reliabilityCode(
					OP_END,
					[]ArgT{PUB_I64},
					[]bool{true},
					ArgContWrap{ArgContentInt64IfSurface: 42},
				),
			},
			instructions: 2,
		},
		"jump": {
			code:         []Code{input, reliabilityCode(OP_JMP, []ArgT{PUB_I64}, []bool{true}, ArgContWrap{ArgContentInt64IfSurface: 42})},
			instructions: 2,
			jumpBlock:    true,
		},
	}
	return cases
}

func BenchmarkExecuteVM(b *testing.B) {
	benchmarkVMOperations(b, false)
}

func BenchmarkReplayVM(b *testing.B) {
	benchmarkVMOperations(b, true)
}

func benchmarkVMOperations(b *testing.B, replay bool) {
	for name, benchmarkCase := range vmBenchmarkCases() {
		b.Run(name, func(b *testing.B) {
			var traces map[int64]TraceStep
			if replay {
				executor := NewExecuteVM(benchmarkCase.code, nil, false, true, benchmarkCase.input, PrivateInput{}, nil)
				if benchmarkCase.jumpBlock {
					executor.Blocks[42] = Block{BeginPC: int64(len(benchmarkCase.code)), EndPC: int64(len(benchmarkCase.code))}
				}
				if err, _ := executor.Run(); err != nil {
					b.Fatalf("prepare execution trace: %v", err)
				}
				traces = executor.Traces
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if replay {
					machine := NewReplayVM(benchmarkCase.code, false, true, nil, benchmarkCase.input, PrivateInput{}, nil)
					if err, _ := machine.Replay(traces); err != nil {
						b.Fatalf("Replay() error = %v", err)
					}
					continue
				}

				machine := NewExecuteVM(benchmarkCase.code, nil, false, true, benchmarkCase.input, PrivateInput{}, nil)
				if benchmarkCase.jumpBlock {
					machine.Blocks[42] = Block{BeginPC: int64(len(benchmarkCase.code)), EndPC: int64(len(benchmarkCase.code))}
				}
				if err, _ := machine.Run(); err != nil {
					b.Fatalf("Run() error = %v", err)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*benchmarkCase.instructions), "ns/instr")
		})
	}
}
