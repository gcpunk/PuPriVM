package vm

const INTERNAL_PUB_VAR_IN_SIGN string = "__internal_pub_in_"
const INTERNAL_PRIV_VAR_IN_SIGN string = "__internal_priv_in_"
const INTERNAL_EXPR_SIGN string = "__internal_expr_"
const INTERNAL_PUB_VAR_OUT_SIGN string = "__internal_pub_out_"
const INTERNAL_PUB_I64_VAR_IN_SIGN string = "__internal_pub_i64_in_"
const INTERNAL_PUB_BYTES_VAR_IN_SIGN string = "__internal_pub_bytes_in_"
const INTERNAL_PRIV_I64_VAR_IN_SIGN string = "__internal_priv_i64_in_"
const INTERNAL_PRIV_BYTES_VAR_IN_SIGN string = "__internal_priv_bytes_in_"

// Code is one VM instruction with typed arguments and source-token positions.
type Code struct {
	OpCode       OpWrap
	ArgType      []ArgTypeWrap
	IsArgSurface []IsSurfaceWrap
	ArgContent   []ArgContWrap
}

type OpWrap struct {
	Code     Op
	TokenPos TokPos
}

type ArgTypeWrap struct {
	Type     ArgT
	TokenPos TokPos
}

type ArgContWrap struct {
	ArgContent               string
	ArgContentInt64IfSurface int64
	ArgContentBytesIfSurface []byte
	TokenPos                 TokPos
}

type IsSurfaceWrap struct {
	IsSurface bool
	TokenPos  TokPos
}

type ArgT byte

type Op byte

const (
	OP_INPUT     Op = 1
	OP_OUTPUT    Op = 3
	OP_ALLOC     Op = 4
	OP_UPDATE    Op = 5
	OP_DROP      Op = 6
	OP_ADD       Op = 7
	OP_SUB       Op = 8
	OP_MUL       Op = 9
	OP_DIV       Op = 10
	OP_EQ_INT    Op = 11
	OP_EQ_BYTES  Op = 12
	OP_LARGE_INT Op = 13
	OP_JMP       Op = 14
	OP_IF        Op = 15
	OP_BEGIN     Op = 16
	OP_END       Op = 17
	OP_CALL_RS   Op = 18
)

const (
	/*
		Public Type
	*/
	PUB_I64 ArgT = iota
	PUB_BYTES

	/*
		Private Type
	*/
	PRIV_I64
	PRIV_BYTES

	/*
		Isolation Type
	*/
	ISO_I64
	ISO_BYTES
)

type PtrKind byte

const (
	PUB_STACK PtrKind = iota
	PUB_HEAP
	PRIV_STACK // 隐私内存由调用者提供，不支持 VM 层更新，支持在外部函数中获取副本可变性
	PRIV_HEAP  // 隐私内存由调用者提供，不支持 VM 层更新，支持在外部函数中获取副本可变性
	ISOLATED_STACK
	ISOLATED_HEAP // 隔离内存，用于存储程序不可访问内容，如 report 等
)

type Ptr struct {
	Kind    PtrKind
	Pointer int64
}

type PublicInput struct {
	Int64 []int64  `json:"int64,omitempty"`
	Bytes [][]byte `json:"bytes,omitempty"`
}

// PrivateInput is the same as the PublicInput,
// the only difference is PrivateInput only exists in executors
type PrivateInput = PublicInput

type PrivateInputExpr struct {
	Kind    PtrKind
	Idx     int64
	HashSum [32]byte
}

type PublicOutput struct {
	Int64 []int64
	Bytes [][]byte
}

type PrivateOutput struct {
	Kind          PtrKind
	Idx           int64
	EncryptedData []byte
}

type PrivateOriginOutputExpr struct {
	Kind    PtrKind
	Idx     int64
	HashSum [32]byte
}

type Block struct {
	BeginPC int64
	EndPC   int64
}

// ==================== 内存差异类型 ====================

// StackDiff 记录 PubMemory 栈的一次变化。
type StackDiff struct {
	Addr int64 // 栈地址
	Pre  int64 // 变化前的值
	Now  int64 // 变化后的值
}

// HeapDiff 记录 PubMemory 堆的一次变化。
type HeapDiff struct {
	Addr int64  // 堆地址
	Pre  []byte // 变化前的数据
	Now  []byte // 变化后的数据
}

// CounterStackDiff 记录 PrivacyMemory / IsolatedMemory 栈的一次变化。
// 相比 StackDiff 额外携带 Counter，因为 Counter 是"只允许更新一次"
// 语义的一部分，回放时必须原样恢复。
type CounterStackDiff struct {
	Addr   int64
	Pre    int64
	Now    int64
	PreCnt int8
	NowCnt int8
}

// CounterHeapDiff 记录 PrivacyMemory / IsolatedMemory 堆的一次变化。
type CounterHeapDiff struct {
	Addr   int64
	Pre    []byte
	Now    []byte
	PreCnt int8
	NowCnt int8
}

// PubMemoryDiff 是 PubMemory 在单步执行中的完整差异。
type PubMemoryDiff struct {
	StackChanges []StackDiff
	HeapChanges  []HeapDiff
}

// CounterMemoryDiff 是 PrivacyMemory / IsolatedMemory 在单步执行中的完整差异。
type CounterMemoryDiff struct {
	StackChanges []CounterStackDiff
	HeapChanges  []CounterHeapDiff
}

// ==================== 单步差异快照 ====================

// TraceStep 是单步执行的完整差异快照，可同时容纳三种内存的改动，
// 以及变量、Block 等跨内存元信息。为 nil 表示该内存本步无改动。
type TraceStep struct {
	Pub           *PubMemoryDiff
	Priv          *CounterMemoryDiff
	Iso           *CounterMemoryDiff
	VarsChanges   []VarsDiff
	BlocksChanges []BlocksDiff
}

// IsEmpty 判断本次 step 是否没有任何改动。
func (t *TraceStep) IsEmpty() bool {
	emptyPub := t.Pub == nil || (len(t.Pub.StackChanges) == 0 && len(t.Pub.HeapChanges) == 0)
	emptyPriv := t.Priv == nil || (len(t.Priv.StackChanges) == 0 && len(t.Priv.HeapChanges) == 0)
	emptyIso := t.Iso == nil || (len(t.Iso.StackChanges) == 0 && len(t.Iso.HeapChanges) == 0)
	return emptyPub && emptyPriv && emptyIso &&
		len(t.VarsChanges) == 0 && len(t.BlocksChanges) == 0
}

// ==================== 变量 / Block 差异 ====================

type VarsDiff struct {
	Name string
	Pre  Ptr
	Now  Ptr
}

type BlocksDiff struct {
	Label int64
	Pre   Block
	Now   Block
}

type TokPos struct {
	Line int64
	Col  int64
}
