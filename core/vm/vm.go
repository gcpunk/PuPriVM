package vm

import (
	"axe-cr/core/utils"
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
)

type VM struct {
	Codes     []Code       // 字节码
	DebugMode bool         // 调试模式
	TraceMode bool         // 是否启用轨迹
	Env       *Environment // 调用外部函数

	// 公共输入
	PubIn PublicInput

	// 隐私输入
	PrivIn PrivateInput

	// 隐私输入表示
	PrivInExpr []PrivateInputExpr

	PC    int64 // 第几行了
	Lines int64 // 真实执行命令函数行数

	Mem    *PubMemory // 简单的堆栈模型
	PreMem *PubMemory // 上一帧的内存状态

	Vars    map[string]Ptr // 变量名称 -> 内存地址
	PreVars map[string]Ptr // 上一帧的变量表

	Blocks    map[int64]Block // 代码标记块
	PreBlocks map[int64]Block // 上一帧的代码标记块

	PrivacyMem    *PrivacyMemory // 隐私内存，用于存储隐私数据，不暴露给验证者，只能直接输入 zkVM
	PrePrivacyMem *PrivacyMemory

	IsolatedMem    *IsolatedMemory // 隔离内存，用于存储程序不可访问内容，如 report 等
	PreIsolatedMem *IsolatedMemory

	Traces map[int64]TraceStep // 执行轨迹, vm.Traces[vm.Lines]

	inputsLoaded bool
}

// NewExecuteVM 创建执行 VM，并初始化各类内存、变量表和轨迹容器。
func NewExecuteVM(
	code []Code,
	env *Environment,
	debug bool,
	traceMode bool,
	pubIn PublicInput,
	privIn PrivateInput,
	privInExpr []PrivateInputExpr,
) *VM {
	return &VM{
		Codes:       code,
		DebugMode:   debug,
		TraceMode:   traceMode,
		Env:         env,
		PubIn:       pubIn,
		PrivIn:      privIn,
		PrivInExpr:  privInExpr,
		PC:          0,
		Lines:       0,
		Mem:         NewMemoryObj(),
		PreMem:      NewMemoryObj(),
		Vars:        make(map[string]Ptr),
		PreVars:     make(map[string]Ptr),
		Blocks:      make(map[int64]Block),
		PreBlocks:   make(map[int64]Block),
		PrivacyMem:  NewPrivacyMemoryObj(),
		IsolatedMem: NewIsolationMemoryObj(),
		Traces:      make(map[int64]TraceStep),
	}
}

func (vm *VM) loadInputs() (error, []TokPos) {
	if vm.inputsLoaded {
		return nil, nil
	}

	// 将输入映射到内存

	// 处理公共输入 Bytes
	for i, pubIn := range vm.PubIn.Bytes {
		name := fmt.Sprintf("%s%d", INTERNAL_PUB_BYTES_VAR_IN_SIGN, i)
		ptr := vm.allocVar(name, PUB_HEAP, int64(len(pubIn)))
		legacyName := fmt.Sprintf("%s%d", INTERNAL_PUB_VAR_IN_SIGN, i)
		if _, exists := vm.Vars[legacyName]; !exists {
			vm.Vars[legacyName] = ptr
		}
		if !vm.updateVarBySurfaceBytesPub(name, pubIn) {
			return &ErrUpdateVarBySurfaceBytes{VarName: name, Surface: pubIn}, nil
		}
	}
	// 处理公共输入 int64
	for i, pubIn := range vm.PubIn.Int64 {
		name := fmt.Sprintf("%s%d", INTERNAL_PUB_I64_VAR_IN_SIGN, i)
		ptr := vm.allocVar(name, PUB_STACK, 0)
		legacyName := fmt.Sprintf("%s%d", INTERNAL_PUB_VAR_IN_SIGN, i)
		if _, exists := vm.Vars[legacyName]; !exists {
			vm.Vars[legacyName] = ptr
		}
		if !vm.updateVarBySurfaceInt64Pub(name, pubIn) {
			return &ErrUpdateVarBySurfaceInt64{VarName: name, Surface: pubIn}, nil
		}
	}

	// 处理隐私输入 Bytes
	for i, privIn := range vm.PrivIn.Bytes {
		name := fmt.Sprintf("%s%d", INTERNAL_PRIV_BYTES_VAR_IN_SIGN, i)
		ptr := vm.allocVar(name, PRIV_HEAP, int64(len(privIn)))
		legacyName := fmt.Sprintf("%s%d", INTERNAL_PRIV_VAR_IN_SIGN, i)
		if _, exists := vm.Vars[legacyName]; !exists {
			vm.Vars[legacyName] = ptr
		}
		if !vm.updateVarBySurfaceBytesPriv(name, privIn) {
			return &ErrUpdateVarBySurfaceBytes{VarName: name, Surface: privIn}, nil
		}
	}
	// 处理隐私输入 int64
	for i, privIn := range vm.PrivIn.Int64 {
		name := fmt.Sprintf("%s%d", INTERNAL_PRIV_I64_VAR_IN_SIGN, i)
		ptr := vm.allocVar(name, PRIV_STACK, 0)
		legacyName := fmt.Sprintf("%s%d", INTERNAL_PRIV_VAR_IN_SIGN, i)
		if _, exists := vm.Vars[legacyName]; !exists {
			vm.Vars[legacyName] = ptr
		}
		if !vm.updateVarBySurfaceInt64Priv(name, privIn) {
			return &ErrUpdateVarBySurfaceInt64{VarName: name, Surface: privIn}, nil
		}
	}

	// 处理隐私输入内存表示（同时表示公共+隐私）
	for i, privIn := range vm.PrivInExpr {
		name := fmt.Sprintf("%s%d", INTERNAL_EXPR_SIGN, i)
		_ = vm.allocVar(name, PRIV_HEAP, 32)
		if !vm.updateVarBySurfaceBytesPriv(name, privIn.HashSum[:]) {
			return &ErrUpdateVarBySurfaceBytes{VarName: name, Surface: privIn.HashSum[:]}, nil
		}
	}
	vm.inputsLoaded = true
	return nil, nil
}

func validateInstruction(ins Code) (error, []TokPos) {
	if len(ins.ArgType) != len(ins.ArgContent) {
		var positions []TokPos
		for _, arg := range ins.ArgType {
			positions = append(positions, arg.TokenPos)
		}
		for _, arg := range ins.ArgContent {
			positions = append(positions, arg.TokenPos)
		}
		return &ErrTypeContentLenMismatch{
			ArgTypeHave: len(ins.ArgType),
			ArgContHave: len(ins.ArgContent),
		}, positions
	}
	if len(ins.ArgType) != len(ins.IsArgSurface) {
		var positions []TokPos
		for _, arg := range ins.ArgType {
			positions = append(positions, arg.TokenPos)
		}
		for _, arg := range ins.IsArgSurface {
			positions = append(positions, arg.TokenPos)
		}
		return &ErrTypeIsSurfaceLenMismatch{
			ArgTypeHave:      len(ins.ArgType),
			ArgIsSurfaceHave: len(ins.IsArgSurface),
		}, positions
	}

	minimum, maximum := 0, 0
	switch ins.OpCode.Code {
	case OP_ALLOC, OP_ADD, OP_SUB, OP_MUL, OP_DIV, OP_EQ_INT, OP_EQ_BYTES, OP_LARGE_INT:
		minimum, maximum = 3, 3
	case OP_UPDATE, OP_IF:
		minimum, maximum = 2, 2
	case OP_DROP, OP_JMP, OP_BEGIN, OP_END:
		minimum, maximum = 1, 1
	case OP_INPUT:
	case OP_OUTPUT, OP_CALL_RS:
		minimum = 1
		maximum = -1
	default:
		return &ErrUnknownOpcode{Opcode: int(ins.OpCode.Code)}, []TokPos{ins.OpCode.TokenPos}
	}
	if len(ins.ArgContent) < minimum || (maximum >= 0 && len(ins.ArgContent) > maximum) {
		if minimum == maximum {
			return fmt.Errorf("opcode %d requires %d arguments, got %d", ins.OpCode.Code, minimum, len(ins.ArgContent)), []TokPos{ins.OpCode.TokenPos}
		}
		return fmt.Errorf("opcode %d has invalid argument count %d", ins.OpCode.Code, len(ins.ArgContent)), []TokPos{ins.OpCode.TokenPos}
	}
	if ins.OpCode.Code == OP_ALLOC {
		rawMemType := ins.ArgContent[1].ArgContentInt64IfSurface
		size := ins.ArgContent[2].ArgContentInt64IfSurface
		if rawMemType < 0 || rawMemType > int64(ISOLATED_HEAP) {
			return &ErrUnsupportedMemType{MemType: PtrKind(rawMemType)}, []TokPos{ins.ArgContent[1].TokenPos}
		}
		memType := PtrKind(rawMemType)
		if (memType == PUB_HEAP || memType == PRIV_HEAP || memType == ISOLATED_HEAP) && size < 0 {
			return fmt.Errorf("negative heap allocation size: %d", size), []TokPos{ins.ArgContent[2].TokenPos}
		}
	}
	return nil, nil
}

var callRSNamePattern = regexp.MustCompile(`^.+__internal_([0-9]+)$`)

// ValidateCode checks serialized VM code before it is trusted by project loading.
func ValidateCode(code []Code) error {
	type block struct {
		label int64
		pos   TokPos
	}
	type labelReference struct {
		label         int64
		instructionAt int
		pos           TokPos
	}
	var stack []block
	labels := make(map[int64]int)
	var references []labelReference

	for pc, instruction := range code {
		if err, _ := validateInstruction(instruction); err != nil {
			return fmt.Errorf("instruction %d: %w", pc, err)
		}
		if err := validateInstructionShape(instruction); err != nil {
			return fmt.Errorf("instruction %d: %w", pc, err)
		}

		switch instruction.OpCode.Code {
		case OP_BEGIN:
			label := instruction.ArgContent[0]
			value := label.ArgContentInt64IfSurface
			if pc == 0 {
				return fmt.Errorf("instruction %d: begin cannot be the first instruction", pc)
			}
			if len(stack) != 0 {
				return fmt.Errorf("instruction %d: nested blocks are not supported", pc)
			}
			if _, exists := labels[value]; exists {
				return fmt.Errorf("instruction %d: block label %d is already defined", pc, value)
			}
			labels[value] = pc
			stack = append(stack, block{label: value, pos: label.TokenPos})
		case OP_END:
			label := instruction.ArgContent[0]
			if len(stack) == 0 {
				return fmt.Errorf("instruction %d: end label %d has no matching begin", pc, label.ArgContentInt64IfSurface)
			}
			open := stack[len(stack)-1]
			if open.label != label.ArgContentInt64IfSurface {
				return fmt.Errorf("instruction %d: end label %d does not match open block label %d", pc, label.ArgContentInt64IfSurface, open.label)
			}
			stack = stack[:len(stack)-1]
		case OP_JMP:
			label := instruction.ArgContent[0]
			references = append(references, labelReference{
				label: label.ArgContentInt64IfSurface, instructionAt: pc, pos: label.TokenPos,
			})
		case OP_IF:
			label := instruction.ArgContent[1]
			references = append(references, labelReference{
				label: label.ArgContentInt64IfSurface, instructionAt: pc, pos: label.TokenPos,
			})
		}
	}
	if len(stack) != 0 {
		open := stack[len(stack)-1]
		return fmt.Errorf("begin label %d has no matching end at line %d, column %d", open.label, open.pos.Line, open.pos.Col)
	}
	for _, reference := range references {
		definition, exists := labels[reference.label]
		if !exists {
			return fmt.Errorf("label %d at line %d, column %d is not defined", reference.label, reference.pos.Line, reference.pos.Col)
		}
		if definition > reference.instructionAt {
			return fmt.Errorf("label %d at line %d, column %d is not registered yet", reference.label, reference.pos.Line, reference.pos.Col)
		}
	}
	return nil
}

func validateInstructionShape(ins Code) error {
	argType := func(index int, expected ...ArgT) bool {
		for _, candidate := range expected {
			if ins.ArgType[index].Type == candidate {
				return true
			}
		}
		return false
	}
	surface := func(index int, expected bool) bool {
		return ins.IsArgSurface[index].IsSurface == expected
	}
	variable := func(index int) bool {
		return !ins.IsArgSurface[index].IsSurface && ins.ArgContent[index].ArgContent != ""
	}

	switch ins.OpCode.Code {
	case OP_INPUT:
		return nil
	case OP_OUTPUT:
		for i := range ins.ArgType {
			if !argType(i, PUB_I64, PUB_BYTES) || !variable(i) {
				return fmt.Errorf("output requires a public variable at argument %d", i+1)
			}
		}
	case OP_ALLOC:
		if !argType(0, PUB_I64) || !variable(0) ||
			!argType(1, PUB_I64) || !surface(1, true) ||
			!argType(2, PUB_I64) || !surface(2, true) {
			return fmt.Errorf("alloc arguments have invalid types or surface flags")
		}
	case OP_UPDATE:
		if !argType(0, PUB_I64, PUB_BYTES, PRIV_I64, PRIV_BYTES, ISO_I64, ISO_BYTES) ||
			!variable(0) || ins.ArgType[0].Type != ins.ArgType[1].Type {
			return fmt.Errorf("update arguments have invalid types or surface flags")
		}
		if !ins.IsArgSurface[1].IsSurface && !variable(1) {
			return fmt.Errorf("update source variable is empty")
		}
	case OP_DROP:
		if !argType(0, PUB_I64, PUB_BYTES, PRIV_I64, PRIV_BYTES, ISO_I64, ISO_BYTES) || !variable(0) {
			return fmt.Errorf("drop requires a variable")
		}
	case OP_ADD, OP_SUB, OP_MUL, OP_DIV, OP_EQ_INT, OP_LARGE_INT:
		if !argType(0, PUB_I64) || !argType(1, PUB_I64) || !argType(2, PUB_I64) ||
			!surface(2, false) || !variable(2) {
			return fmt.Errorf("integer operation arguments have invalid types or result")
		}
		for i := 0; i < 2; i++ {
			if !surface(i, true) && !variable(i) {
				return fmt.Errorf("integer operand variable is empty at argument %d", i+1)
			}
		}
	case OP_EQ_BYTES:
		if !argType(0, PUB_BYTES) || !argType(1, PUB_BYTES) || !argType(2, PUB_I64) ||
			!surface(2, false) || !variable(2) {
			return fmt.Errorf("byte comparison arguments have invalid types or result")
		}
		for i := 0; i < 2; i++ {
			if !surface(i, true) && !variable(i) {
				return fmt.Errorf("byte operand variable is empty at argument %d", i+1)
			}
		}
	case OP_IF:
		if !argType(0, PUB_I64) || !argType(1, PUB_I64) || !surface(1, true) {
			return fmt.Errorf("if arguments have invalid types or surface flags")
		}
		if !surface(0, true) && !variable(0) {
			return fmt.Errorf("if condition variable is empty")
		}
		if surface(0, true) && ins.ArgContent[0].ArgContentInt64IfSurface != 0 &&
			ins.ArgContent[0].ArgContentInt64IfSurface != 1 {
			return fmt.Errorf("if literal condition must be 0 or 1")
		}
	case OP_JMP, OP_BEGIN, OP_END:
		if !argType(0, PUB_I64) || !surface(0, true) {
			return fmt.Errorf("label instruction requires a surface int64 label")
		}
	case OP_CALL_RS:
		if !argType(0, PUB_BYTES) || !surface(0, true) {
			return fmt.Errorf("call_rs requires a surface function name")
		}
		name := string(ins.ArgContent[0].ArgContentBytesIfSurface)
		matches := callRSNamePattern.FindStringSubmatch(name)
		if len(matches) != 2 {
			return fmt.Errorf("call_rs function name %q is invalid", name)
		}
		index, err := strconv.Atoi(matches[1])
		if err != nil || index > 127 {
			return fmt.Errorf("call_rs index in %q must be between 0 and 127", name)
		}
		for i := 1; i < len(ins.ArgType); i++ {
			if !argType(i, PUB_I64, PUB_BYTES, PRIV_I64, PRIV_BYTES) || !variable(i) {
				return fmt.Errorf("call_rs input must be a public or private variable at argument %d", i+1)
			}
		}
	}
	return nil
}

// Run executes the VM instruction stream and records memory diffs when tracing is enabled.
func (vm *VM) Run() (error, []TokPos) {
	if err, positions := vm.loadInputs(); err != nil {
		return err, positions
	}
	if vm.TraceMode {
		vm.Traces[0] = TraceStep{
			Pub:           new(vm.Mem.getDiff(NewMemoryObj())),
			Priv:          new(vm.PrivacyMem.getDiff(NewPrivacyMemoryObj())),
			Iso:           new(vm.IsolatedMem.getDiff(NewIsolationMemoryObj())),
			VarsChanges:   vm.getVarsDiff(),
			BlocksChanges: vm.getBlocksDiff(),
		}
	}

	for vm.PC < int64(len(vm.Codes)) {
		ins := vm.Codes[vm.PC]

		if vm.DebugMode {
			// todo
		}

		if vm.TraceMode {
			vm.PreMem = vm.Mem.copy()
			vm.PrePrivacyMem = vm.PrivacyMem.copy()
			vm.PreIsolatedMem = vm.IsolatedMem.copy()
			vm.PreVars = vm.copyVars()
			vm.PreBlocks = vm.copyBlocks()
		}

		if err, positions := validateInstruction(ins); err != nil {
			return err, positions
		}

		// todo : fmt 和 types 由 compiler 保证
		switch ins.OpCode.Code {
		case OP_INPUT:
			/*
				Code{
					OpCode:       OpWrap{OP_INPUT,TokPos{..}},
					ArgType:      nil,
					IsArgSurface: nil,
					ArgContent:   nil,
				}
			*/

			// 开头标志性语句，无实际语义

			vm.PC++
			vm.Lines++

		case OP_OUTPUT:
			/*
				Code{
					OpCode:       OpWrap{OP_OUTPUT,TokPos{..}},
					ArgType:      []ArgTypeWrap{..},
					IsArgSurface: []IsSurfaceWrap{..},
					ArgContent:   []ArgContWrap{..},
				}
			*/

			// 只允许返回 Public 内存（Privacy 内存都是隐私输入的内容，而 Isolation 内存是运行时 VM 元数据）
			// 字面值也不允许返回，因为这是提前知道的，根本不需要计算，属于程序错误，由编译期保证
			// 类型安全也在编译期保证
			// OUTPUT 是最后一句，编译期保证

			for idx, contVar := range ins.ArgContent {
				// create isolation memory
				nicknameVar := fmt.Sprintf("%v%d", INTERNAL_PUB_VAR_OUT_SIGN, idx)
				memType := ins.ArgType[idx].Type
				switch memType {
				case PUB_I64:
					// 位于 PUB_STACK 上，转储到 ISOLATED_STACK
					cont, ok := vm.getInt64VarPub(contVar.ArgContent)
					if !ok {
						return &ErrVarNotFound{Name: contVar.ArgContent}, []TokPos{contVar.TokenPos}
					}
					ptr := vm.allocVar(nicknameVar, ISOLATED_STACK, 0)
					// 写入
					ok = vm.IsolatedMem.writeStack(cont, ptr)
					if !ok {
						return &ErrIsolationMemInaccessible{nicknameVar}, []TokPos{contVar.TokenPos}
					}
				case PUB_BYTES:
					// 位于 PUB_HEAP 上，转储到 ISOLATED_STACK
					cont, ok := vm.getBytesVarPub(contVar.ArgContent)
					if !ok {
						return &ErrVarNotFound{Name: contVar.ArgContent}, []TokPos{contVar.TokenPos}
					}
					ptr := vm.allocVar(nicknameVar, ISOLATED_HEAP, int64(len(cont)))
					// 写入
					ok = vm.IsolatedMem.writeHeap(cont, ptr)
					if !ok {
						return &ErrIsolationMemInaccessible{nicknameVar}, []TokPos{contVar.TokenPos}
					}
				case PRIV_I64:
					// 不可返回（若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrOutputIsPrivMem{
						VarName:   contVar.ArgContent,
						ReturnIdx: idx,
					}, []TokPos{contVar.TokenPos}
				case PRIV_BYTES:
					// 不可返回（若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrOutputIsPrivMem{
						VarName:   contVar.ArgContent,
						ReturnIdx: idx,
					}, []TokPos{contVar.TokenPos}
				case ISO_I64:
					// 作为返回类型，在返回内存中，不能返回自身（若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrOutputIsIsoMem{
						VarName:   contVar.ArgContent,
						ReturnIdx: idx,
					}, []TokPos{contVar.TokenPos}
				case ISO_BYTES:
					// 作为返回类型，在返回内存中，不能返回自身（若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrOutputIsIsoMem{
						VarName:   contVar.ArgContent,
						ReturnIdx: idx,
					}, []TokPos{contVar.TokenPos}
				default:
					return &ErrUnsupportedMemType{MemType: PtrKind(memType)}, []TokPos{contVar.TokenPos}
				}
			}

			vm.PC++
			vm.Lines++

		case OP_ALLOC:
			/*
				ArgType:
					var_name
					int64
					int64

				ArgContent
					varname _> 变量名称
					mem_type -> 内存类型（PUB_I64, PUB_BYTES)
					size -> 分配内存大小 (如果为 heap）

				Code{
					OpCode:       OpWrap{OP_OUTPUT,TokPos{..}},
					ArgType:      []ArgTypeWrap{..},
					IsArgSurface: []IsSurfaceWrap{..},
					ArgContent:   []ArgContWrap{..},
				}
			*/

			// 编译期保证：ins.IsArgSurface[0].IsSurface==0（变量名不为字面值）
			varName := ins.ArgContent[0].ArgContent

			// 编译期保证：ins.ArgContent[1].ArgContent 为合法类型
			// 编译期保证：ins.IsArgSurface[1~2].IsSurface==1（MemType 和 Size 为字面值）
			memType := PtrKind(ins.ArgContent[1].ArgContentInt64IfSurface)
			size := ins.ArgContent[2].ArgContentInt64IfSurface

			vm.allocVar(varName, memType, size)

			vm.PC++
			vm.Lines++

		case OP_UPDATE:
			/*
				Code{
					OpCode:       OpWrap{OP_UPDATE,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 这里两个类型应该相等，编译期保证
					IsArgSurface: []IsSurfaceWrap{..}, // 第一个应该是变量名，第二个可以是表面值
					ArgContent:   []ArgContWrap{..},
				}
			*/

			varName := ins.ArgContent[0].ArgContent
			varType := ins.ArgType[0].Type
			switch ins.IsArgSurface[1].IsSurface {
			case true:
				// targetVal is surface val
				switch varType {
				case PUB_I64:
					targetVal := ins.ArgContent[1].ArgContentInt64IfSurface
					ok := vm.updateVarBySurfaceInt64Pub(varName, targetVal)
					if !ok {
						return &ErrUpdateVarBySurfaceInt64{
							VarName: varName,
							Surface: targetVal,
						}, []TokPos{ins.ArgContent[0].TokenPos}
					}
				case PUB_BYTES:
					targetVal := ins.ArgContent[1].ArgContentBytesIfSurface
					ok := vm.updateVarBySurfaceBytesPub(varName, targetVal)
					if !ok {
						return &ErrUpdateVarBySurfaceBytes{
							VarName: varName,
							Surface: targetVal,
						}, []TokPos{ins.ArgContent[0].TokenPos}
					}
				case PRIV_I64:
					// priv mem only write at the program started to load to priv input
					// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrUpdatePrivVarBySurface{
						VarName: varName,
					}, []TokPos{ins.ArgContent[0].TokenPos}
				case PRIV_BYTES:
					// priv mem only write at the program started to load to priv input
					// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrUpdatePrivVarBySurface{
						VarName: varName,
					}, []TokPos{ins.ArgContent[0].TokenPos}
				case ISO_I64:
					// Isolation memory is written only by external function results.
					// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrIsolationMemInaccessible{VarName: varName}, []TokPos{ins.ArgContent[0].TokenPos}
				case ISO_BYTES:
					// Isolation memory is written only by external function results.
					// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrIsolationMemInaccessible{VarName: varName}, []TokPos{ins.ArgContent[0].TokenPos}
				default:
					return &ErrUnsupportedMemType{MemType: PtrKind(varType)}, []TokPos{ins.ArgContent[0].TokenPos}
				}
			case false:
				// targetVal is not surface val, but a var
				targetVarName := ins.ArgContent[1].ArgContent
				targetVarType := ins.ArgType[1].Type
				switch varType {
				case PUB_I64:
					switch targetVarType {
					case PUB_I64:
						targetVal, ok := vm.getInt64VarPub(targetVarName)
						if !ok {
							return &ErrVarNotFound{Name: targetVarName}, []TokPos{ins.ArgContent[0].TokenPos}
						}
						ok = vm.updateVarBySurfaceInt64Pub(varName, targetVal)
						if !ok {
							return &ErrUpdateVarBySurfaceInt64{
								VarName: varName,
								Surface: targetVal,
							}, []TokPos{ins.ArgContent[0].TokenPos}
						}
					case PUB_BYTES:
						return &ErrTypeMismatch{
							Expected: "PUB_I64",
							Got:      "PUB_BYTES",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					case PRIV_I64:
						return &ErrTypeMismatch{
							Expected: "PUB_I64",
							Got:      "PRIV_I64",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					case PRIV_BYTES:
						return &ErrTypeMismatch{
							Expected: "PUB_I64",
							Got:      "PRIV_BYTES",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					case ISO_I64:
						return &ErrTypeMismatch{
							Expected: "PUB_I64",
							Got:      "ISO_I64",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					case ISO_BYTES:
						return &ErrTypeMismatch{
							Expected: "PUB_I64",
							Got:      "ISO_BYTES",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					default:
						return &ErrUnsupportedMemType{MemType: PtrKind(targetVarType)}, []TokPos{ins.ArgContent[1].TokenPos}
					}

				case PUB_BYTES:
					switch ins.ArgType[1].Type {
					case PUB_I64:
						return &ErrTypeMismatch{
							Expected: "PUB_BYTES",
							Got:      "PUB_I64",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					case PUB_BYTES:
						targetVal, ok := vm.getBytesVarPub(targetVarName)
						if !ok {
							return &ErrVarNotFound{Name: targetVarName}, []TokPos{ins.ArgContent[1].TokenPos}
						}
						ok = vm.updateVarBySurfaceBytesPub(varName, targetVal)
						if !ok {
							return &ErrUpdateVarBySurfaceBytes{
								VarName: varName,
								Surface: targetVal,
							}, []TokPos{ins.ArgContent[1].TokenPos}
						}
					case PRIV_I64:
						return &ErrTypeMismatch{
							Expected: "PUB_BYTES",
							Got:      "PRIV_I64",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					case PRIV_BYTES:
						return &ErrTypeMismatch{
							Expected: "PUB_BYTES",
							Got:      "PRIV_BYTES",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					case ISO_I64:
						return &ErrTypeMismatch{
							Expected: "PUB_BYTES",
							Got:      "ISO_I64",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					case ISO_BYTES:
						return &ErrTypeMismatch{
							Expected: "PUB_BYTES",
							Got:      "ISO_BYTES",
						}, []TokPos{ins.ArgContent[1].TokenPos}
					}

				case PRIV_I64:
					// priv mem only write at the program started to load to priv input
					// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrUpdatePrivVarBySurface{
						VarName: varName,
					}, []TokPos{ins.ArgContent[0].TokenPos}
				case PRIV_BYTES:
					// priv mem only write at the program started to load to priv input
					// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrUpdatePrivVarBySurface{
						VarName: varName,
					}, []TokPos{ins.ArgContent[0].TokenPos}
				case ISO_I64:
					// Isolation memory is written only by external function results.
					// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrIsolationMemInaccessible{VarName: varName}, []TokPos{ins.ArgContent[0].TokenPos}
				case ISO_BYTES:
					// Isolation memory is written only by external function results.
					// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrIsolationMemInaccessible{VarName: varName}, []TokPos{ins.ArgContent[0].TokenPos}
				default:
					return &ErrUnsupportedMemType{MemType: PtrKind(varType)}, []TokPos{ins.ArgContent[0].TokenPos}
				}
			}

			vm.PC++
			vm.Lines++

		case OP_DROP:
			/*
				Code{
					OpCode:       OpWrap{OP_UPDATE,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 这里类型任意
					IsArgSurface: []IsSurfaceWrap{..}, // 不应该是字面值，由编译期保证
					ArgContent:   []ArgContWrap{..}, // 任意存在变量
				}
			*/

			varName := ins.ArgContent[0].ArgContent

			err := vm.dropVar(varName)
			if err != nil {
				return &ErrVarDrop{Name: varName}, []TokPos{ins.ArgContent[0].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_ADD:
			/*
				OP_ADD

				ArgType:
					PUB_I64
					PUB_I64

				Code{
					OpCode:       OpWrap{OP_ADD,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 类型都为 PUB_I64
					IsArgSurface: []IsSurfaceWrap{..}, // 第三个一定为非字面值，编译期保证
					ArgContent:   []ArgContWrap{..}, // 第三个一定为变量
				}
			*/

			var aNum, bNum, res int64
			var err error
			var errPos []TokPos
			var ok bool

			// 先提取 a
			aNum, err, errPos, ok = vm.extractArithmeticToken(ins, 0)
			if !ok {
				return err, errPos
			}

			// 再提取 b
			bNum, err, errPos, ok = vm.extractArithmeticToken(ins, 1)
			if !ok {
				return err, errPos
			}

			res = aNum + bNum

			resVarName := ins.ArgContent[2].ArgContent

			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_SUB:
			/*
				OP_SUB

				ArgType:
					PUB_I64
					PUB_I64

				Code{
					OpCode:       OpWrap{OP_SUB,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 类型都为 PUB_I64
					IsArgSurface: []IsSurfaceWrap{..}, // 第三个一定为非字面值，编译期保证
					ArgContent:   []ArgContWrap{..}, // 第三个一定为变量
				}
			*/

			var aNum, bNum, res int64
			var err error
			var errPos []TokPos
			var ok bool

			// 先提取 a
			aNum, err, errPos, ok = vm.extractArithmeticToken(ins, 0)
			if !ok {
				return err, errPos
			}

			// 再提取 b
			bNum, err, errPos, ok = vm.extractArithmeticToken(ins, 1)
			if !ok {
				return err, errPos
			}

			res = aNum - bNum

			resVarName := ins.ArgContent[2].ArgContent

			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_MUL:
			/*
				OP_MUL

				ArgType:
					PUB_I64
					PUB_I64

				Code{
					OpCode:       OpWrap{OP_MUL,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 类型都为 PUB_I64
					IsArgSurface: []IsSurfaceWrap{..}, // 第三个一定为非字面值，编译期保证
					ArgContent:   []ArgContWrap{..}, // 第三个一定为变量
				}
			*/

			var aNum, bNum, res int64
			var err error
			var errPos []TokPos
			var ok bool

			// 先提取 a
			aNum, err, errPos, ok = vm.extractArithmeticToken(ins, 0)
			if !ok {
				return err, errPos
			}

			// 再提取 b
			bNum, err, errPos, ok = vm.extractArithmeticToken(ins, 1)
			if !ok {
				return err, errPos
			}

			res = aNum * bNum

			resVarName := ins.ArgContent[2].ArgContent

			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_DIV:
			/*
				OP_DIV

				ArgType:
					PUB_I64
					PUB_I64

				Code{
					OpCode:       OpWrap{OP_DIV,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 类型都为 PUB_I64
					IsArgSurface: []IsSurfaceWrap{..}, // 第三个一定为非字面值，编译期保证
					ArgContent:   []ArgContWrap{..}, // 第三个一定为变量
				}
			*/

			var aNum, bNum, res int64
			var err error
			var errPos []TokPos
			var ok bool

			// 先提取 a
			aNum, err, errPos, ok = vm.extractArithmeticToken(ins, 0)
			if !ok {
				return err, errPos
			}

			// 再提取 b
			bNum, err, errPos, ok = vm.extractArithmeticToken(ins, 1)
			if !ok {
				return err, errPos
			}

			if bNum == 0 {
				return &ErrArithmetic{Operation: "div", Err: errors.New("division by zero")}, errPos
			}
			res = aNum / bNum

			resVarName := ins.ArgContent[2].ArgContent

			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_EQ_INT:
			/*
				OP_EQ_INT

				ArgType:
					PUB_I64
					PUB_I64

				Code{
					OpCode:       OpWrap{OP_EQ_INT,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 类型都为 PUB_I64
					IsArgSurface: []IsSurfaceWrap{..}, // 第三个一定为非字面值，编译期保证
					ArgContent:   []ArgContWrap{..}, // 第三个一定为变量
				}
			*/

			var aNum, bNum, res int64
			var err error
			var errPos []TokPos
			var ok bool

			// 先提取 a
			aNum, err, errPos, ok = vm.extractArithmeticToken(ins, 0)
			if !ok {
				return err, errPos
			}

			// 再提取 b
			bNum, err, errPos, ok = vm.extractArithmeticToken(ins, 1)
			if !ok {
				return err, errPos
			}

			resBool := aNum == bNum
			switch resBool {
			case true:
				res = 1
			case false:
				res = 0
			}

			resVarName := ins.ArgContent[2].ArgContent

			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_EQ_BYTES:
			/*
				OP_EQ_BYTES

				ArgType:
					PUB_I64
					PUB_I64

				Code{
					OpCode:       OpWrap{OP_EQ_BYTES,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 前两个类型为 PUB_BYTES, 第三个是 PUB_I64
					IsArgSurface: []IsSurfaceWrap{..}, // 第三个一定为非字面值，编译期保证
					ArgContent:   []ArgContWrap{..}, // 第三个一定为变量
				}
			*/

			var aBytes, bBytes []byte
			var res int64
			var err error
			var errPos []TokPos
			var ok bool

			// 先提取 a
			aBytes, err, errPos, ok = vm.extractArithmeticTokenBytes(ins, 0)
			if !ok {
				return err, errPos
			}

			// 再提取 b
			bBytes, err, errPos, ok = vm.extractArithmeticTokenBytes(ins, 1)
			if !ok {
				return err, errPos
			}

			resBool := bytes.Equal(aBytes, bBytes)
			switch resBool {
			case true:
				res = 1
			case false:
				res = 0
			}

			resVarName := ins.ArgContent[2].ArgContent

			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_LARGE_INT:
			/*
				OP_LARGE_INT

				ArgType:
					PUB_I64
					PUB_I64

				Code{
					OpCode:       OpWrap{OP_LARGE_INT,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 类型都为 PUB_I64
					IsArgSurface: []IsSurfaceWrap{..}, // 第三个一定为非字面值，编译期保证
					ArgContent:   []ArgContWrap{..}, // 第三个一定为变量
				}
			*/

			var aNum, bNum, res int64
			var err error
			var errPos []TokPos
			var ok bool

			// 先提取 a
			aNum, err, errPos, ok = vm.extractArithmeticToken(ins, 0)
			if !ok {
				return err, errPos
			}

			// 再提取 b
			bNum, err, errPos, ok = vm.extractArithmeticToken(ins, 1)
			if !ok {
				return err, errPos
			}

			resBool := aNum > bNum
			switch resBool {
			case true:
				res = 1
			case false:
				res = 0
			}

			resVarName := ins.ArgContent[2].ArgContent

			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_JMP:
			/*
				OP_JMP

				ArgType
					PUB_I64

				ArgContent
					LabelSign

				Code{
						OpCode:       OpWrap{OP_JMP,TokPos{..}},
						ArgType:      []ArgTypeWrap{..}, // 一个 PUB_I64
						IsArgSurface: []IsSurfaceWrap{..}, // 字面值，编译期保证
						ArgContent:   []ArgContWrap{..},
				}
			*/

			labelSign := ins.ArgContent[0].ArgContentInt64IfSurface

			tgtBlock, ok := vm.Blocks[labelSign]
			if !ok {
				return &ErrLabelNotFound{Label: labelSign}, []TokPos{ins.ArgContent[0].TokenPos}
			}
			if tgtBlock.BeginPC <= 0 {
				return &ErrBlockLabelInvalid{
					Label:  labelSign,
					Reason: "invalid begin pc, should be > 0",
				}, []TokPos{ins.ArgContent[0].TokenPos}
			}
			if tgtBlock.EndPC <= 0 {
				return &ErrBlockNotClosed{
					Label: labelSign,
				}, []TokPos{
					ins.ArgContent[0].TokenPos,
				}
			}
			if tgtBlock.EndPC < tgtBlock.BeginPC {
				// （若编译期无误，这里永远不会到达）
				return &ErrBlockLabelInvalid{
					Label:  labelSign,
					Reason: "end pc even comes before begin pc, this should be found in compiling",
				}, []TokPos{ins.ArgContent[0].TokenPos}
			}

			vm.PC = tgtBlock.BeginPC
			vm.Lines++

		case OP_IF:
			/*
				OP_IF

				ArgType
					PUB_I64
					PUB_I64

				ArgContent
					ConditionBool
					LabelSign

				Code{
					OpCode:       OpWrap{OP_IF,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 两个 PUB_I64
					IsArgSurface: []IsSurfaceWrap{..}, //第一个不做要求，第二个字面值，编译期保证
					ArgContent:   []ArgContWrap{..},
				}
			*/

			var condition bool
			rawConditionType := ins.ArgType[0].Type
			switch rawConditionType {
			case PUB_I64:
				switch ins.IsArgSurface[0].IsSurface {
				case true:
					conditionInt64 := ins.ArgContent[0].ArgContentInt64IfSurface
					switch conditionInt64 {
					case 0:
						condition = false
					case 1:
						condition = true
					default:
						return &ErrIfConditionIsNotBoolInt64{Get: conditionInt64}, []TokPos{ins.ArgContent[0].TokenPos}
					}
				case false:
					conditionVarName := ins.ArgContent[0].ArgContent
					conditionInt64, ok := vm.getInt64VarPub(conditionVarName)
					if !ok {
						return &ErrVarNotFound{Name: conditionVarName}, []TokPos{ins.ArgContent[0].TokenPos}
					}
					switch conditionInt64 {
					case 0:
						condition = false
					case 1:
						condition = true
					default:
						return &ErrIfConditionIsNotBoolInt64{Get: conditionInt64}, []TokPos{ins.ArgContent[0].TokenPos}
					}
				}
			case PUB_BYTES:
				return &ErrTypeMismatch{Expected: "PUB_I64", Got: "PUB_BYTES"}, []TokPos{ins.ArgType[0].TokenPos}
			case PRIV_I64:
				return &ErrTypeMismatch{Expected: "PUB_I64", Got: "PRIV_I64"}, []TokPos{ins.ArgType[0].TokenPos}
			case PRIV_BYTES:
				return &ErrTypeMismatch{Expected: "PUB_I64", Got: "PRIV_BYTES"}, []TokPos{ins.ArgType[0].TokenPos}
			case ISO_I64:
				return &ErrTypeMismatch{Expected: "PUB_I64", Got: "ISO_I64"}, []TokPos{ins.ArgType[0].TokenPos}
			case ISO_BYTES:
				return &ErrTypeMismatch{Expected: "PUB_I64", Got: "ISO_BYTES"}, []TokPos{ins.ArgType[0].TokenPos}
			default:
				return &ErrUnsupportedMemType{MemType: PtrKind(rawConditionType)}, []TokPos{ins.ArgType[0].TokenPos}
			}

			switch condition {
			case false:
				// false, 跳过 label
				vm.PC++
				vm.Lines++
			case true:
				labelSign := ins.ArgContent[1].ArgContentInt64IfSurface

				tgtBlock, ok := vm.Blocks[labelSign]
				if !ok {
					return &ErrLabelNotFound{Label: labelSign}, []TokPos{ins.ArgContent[0].TokenPos}
				}
				if tgtBlock.BeginPC <= 0 {
					return &ErrBlockLabelInvalid{
						Label:  labelSign,
						Reason: "invalid begin pc, should be > 0",
					}, []TokPos{ins.ArgContent[0].TokenPos}
				}
				if tgtBlock.EndPC <= 0 {
					return &ErrBlockNotClosed{
						Label: labelSign,
					}, []TokPos{
						ins.ArgContent[0].TokenPos,
					}
				}
				if tgtBlock.EndPC < tgtBlock.BeginPC {
					// （若编译期无误，这里永远不会到达）
					return &ErrBlockLabelInvalid{
						Label:  labelSign,
						Reason: "end pc even comes before begin pc, this should be found in compiling",
					}, []TokPos{ins.ArgContent[0].TokenPos}
				}

				vm.PC = tgtBlock.BeginPC
				vm.Lines++
			}

		case OP_BEGIN:
			/*
				OP_BEGIN

				ArgType
					PUB_I64

				ArgContent
					LabelSign

				Code{
					OpCode:       OpWrap{OP_BEGIN,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 一个 PUB_I64
					IsArgSurface: []IsSurfaceWrap{..}, // 第一个字面值，编译期保证
					ArgContent:   []ArgContWrap{..},
				}
			*/

			beginPC := vm.PC - 1
			if beginPC < 0 {
				return fmt.Errorf("BEGIN at pc %d has no preceding block entry", vm.PC), []TokPos{ins.OpCode.TokenPos}
			}
			var endPC int64
			labelSign := ins.ArgContent[0].ArgContentInt64IfSurface
			isEndExists := false

		searchEnd:
			for nowPC, nowIns := range vm.Codes[beginPC:] {
				switch nowIns.OpCode.Code {
				case OP_END:
					if len(nowIns.ArgContent) == 0 {
						return fmt.Errorf("END at pc %d has no label", beginPC+int64(nowPC)), []TokPos{nowIns.OpCode.TokenPos}
					}
					// 遇到 end, 检查 label
					if nowIns.ArgContent[0].ArgContentInt64IfSurface != labelSign {
						// 不是当前 label 的 end
						continue
					}
					// 是当前 label 的 end,记录
					isEndExists = true
					endPC = int64(nowPC) - 1
					break searchEnd
				default:
					// 这也意味着不能嵌套 block
					continue
				}
			}

			if !isEndExists {
				// do not found end
				return &ErrBlockNotClosed{Label: labelSign}, []TokPos{ins.ArgContent[0].TokenPos}
			}

			// 存在，记录
			block := Block{
				BeginPC: beginPC,
				EndPC:   endPC,
			}

			vm.Blocks[labelSign] = block

			vm.PC = endPC + 2 // 跳过 block body 和 end，到达 end 后一条指令
			vm.Lines++

		case OP_END:
			// 理论上不可能到达这个位置
			// 因为已经在 OP_BEGIN 处理
			return &ErrUnexpectedEnd{Label: ins.ArgContent[0].ArgContentInt64IfSurface}, []TokPos{ins.ArgContent[0].TokenPos}

		case OP_CALL_RS:
			/*
				OP_CALL_RS

				ArgType (example)
					func_name
					int64
					int64 / bytes
					... n 个

				ArgContent (example)
					funname
					inNum
					outNum
					i0
					i1
					o0

				Code{
					OpCode:       OpWrap{OP_CALL_RS,TokPos{..}},
					ArgType:      []ArgTypeWrap{..}, // 一个 PUB_BYTES, 后面不限，由编译期保证
					IsArgSurface: []IsSurfaceWrap{..}, // 第一个是字面值，后面的不限，由编译期保证
					ArgContent:   []ArgContWrap{..},
				}
			*/

			// 此处个数不定，为了简化，出错位置统一定位在 call... 关键字
			sourcePosCall := ins.OpCode.TokenPos

			// 匹配 "__internal_数字" 在字符串末尾, 这是编译器用于判定统一函数调用次数
			re := regexp.MustCompile(`__internal_(\d+)$`)
			if len(ins.ArgContent) == 0 {
				return &ErrFuncNameInvalid{Name: ""}, []TokPos{sourcePosCall}
			}
			matches := re.FindStringSubmatch(string(ins.ArgContent[0].ArgContentBytesIfSurface))

			if len(matches) < 2 {
				// 没有匹配到，返回原字符串和错误
				return &ErrFuncNameInvalid{Name: string(ins.ArgContent[0].ArgContentBytesIfSurface)}, []TokPos{sourcePosCall}
			}

			// 提取数字
			funCallIdx, err := strconv.Atoi(matches[1])
			if err != nil {
				return &ErrFuncNameInvalid{Name: string(ins.ArgContent[0].ArgContentBytesIfSurface)}, []TokPos{sourcePosCall}
			}
			if funCallIdx > 127 {
				return &ErrFuncNameInvalid{Name: string(ins.ArgContent[0].ArgContentBytesIfSurface)}, []TokPos{sourcePosCall}
			}

			// 删除后缀，返回剩余部分
			funName := re.ReplaceAllString(string(ins.ArgContent[0].ArgContentBytesIfSurface), "")

			// 获取函数运行要求
			if vm.Env == nil {
				return &ErrFuncNotFound{Name: funName}, []TokPos{sourcePosCall}
			}
			req := vm.Env.Funcs[funName]
			if req == nil {
				return &ErrFuncNotFound{Name: funName}, []TokPos{sourcePosCall}
			}
			if vm.Env.CallRS == nil {
				return fmt.Errorf("RS function caller is unavailable"), []TokPos{sourcePosCall}
			}

			// 检查参数 (没有输出参数，因为它是隐私内存，不需要显式赋值)是否符合函数调用要求
			// 构造参数
			ini := make(map[int]int64, len(req.ReqInput))
			inb := make(map[int][]byte, len(req.ReqInput))
			if len(ins.ArgContent) < len(req.ReqInput)+1 {
				return &ErrFuncInputCount{
					Name:     funName,
					Expected: len(req.ReqInput),
					Got:      len(ins.ArgContent) - 1,
				}, []TokPos{sourcePosCall}
			}
			for i, r := range req.ReqInput {
				kind := vm.Vars[ins.ArgContent[i+1].ArgContent].Kind
				if r == "BYTES" {
					// require for bytes (pub and priv is acceptable)

					var val []byte
					switch kind {
					case PUB_HEAP:
						var ok bool
						val, ok = vm.getBytesVarPub(ins.ArgContent[i+1].ArgContent)
						if !ok {
							return &ErrVarNotFound{Name: ins.ArgContent[i+1].ArgContent}, []TokPos{sourcePosCall}
						}
					case PRIV_HEAP:
						var ok bool
						val, ok = vm.getBytesVarPriv(ins.ArgContent[i+1].ArgContent)
						if !ok {
							return &ErrVarNotFound{Name: ins.ArgContent[i+1].ArgContent}, []TokPos{sourcePosCall}
						}
					default:
						return &ErrTypeMismatch{
							Expected: "PUB_BYTES or PRIV_BYTES",
							Got:      fmt.Sprintf("%v", kind),
						}, []TokPos{sourcePosCall}
					}

					inb[i] = val
					continue
				} else if r == "I64" {
					// require for int64 (pub and priv is acceptable)

					var val int64
					switch kind {
					case PUB_STACK:
						var ok bool
						val, ok = vm.getInt64VarPub(ins.ArgContent[i+1].ArgContent)
						if !ok {
							return &ErrVarNotFound{Name: ins.ArgContent[i+1].ArgContent}, []TokPos{sourcePosCall}
						}
					case PRIV_STACK:
						var ok bool
						val, ok = vm.getInt64VarPriv(ins.ArgContent[i+1].ArgContent)
						if !ok {
							return &ErrVarNotFound{Name: ins.ArgContent[i+1].ArgContent}, []TokPos{sourcePosCall}
						}
					default:
						return &ErrTypeMismatch{
							Expected: "PUB_I64 or PRIV_I64",
							Got:      fmt.Sprintf("%v", kind),
						}, []TokPos{sourcePosCall}
					}

					ini[i] = val
					continue
				} else {
					return &ErrTypeMismatch{
						Expected: "PUB_BYTES or PUB_I64",
						Got:      fmt.Sprintf("%v", kind),
					}, []TokPos{sourcePosCall}
				}
			}

			// 运行函数
			result, err := vm.Env.CallRS(funName, ini, inb, int8(funCallIdx))
			if err != nil {
				return &ErrCallFunctionFailed{
					FunName:  funName,
					Detailed: fmt.Sprintf("%v", err),
				}, []TokPos{sourcePosCall}
			}
			if result == nil {
				return &ErrCallFunctionFailed{
					FunName:  funName,
					Detailed: "function caller returned no result",
				}, []TokPos{sourcePosCall}
			}

			// 解析文件
			// 读取公共输出（公共内存）、加密输出（隐私内存）、原结果承诺（隐私内存表示，公共内存）
			pvContent, err := os.ReadFile(result.PvPath)
			if err != nil {
				return &ErrReadFileFailed{
					Path:     result.PvPath,
					Detailed: fmt.Sprintf("Failed to read pv file: %v", err),
				}, []TokPos{sourcePosCall}
			}
			// 解析
			parseRes, err := utils.SerializeSP1output(string(pvContent))
			if err != nil {
				return &ErrParsePvFailed{
					Path:     result.PvPath,
					Detailed: fmt.Sprintf("Failed to parse pv file: %v", err),
				}, []TokPos{sourcePosCall}
			}

			// 加载到内存中
			// 公共输出（第一次 commit）
			pubOutsFroCall := parseRes.FirstCommit
			for i, val := range pubOutsFroCall.Values {
				varNameThis := fmt.Sprintf("__internal_%s_%d_pub_out_%d", funName, funCallIdx, i)
				switch val.Type {
				case utils.TypeInt64:
					_ = vm.allocVar(varNameThis, PUB_STACK, 0)
					n, ok := val.Value.(int64)
					if !ok {
						return &ErrCallInt64Assert{
							VarName: varNameThis,
							Surface: val.Value,
						}, []TokPos{sourcePosCall}
					}
					ok = vm.updateVarBySurfaceInt64Pub(varNameThis, n)
					if !ok {
						return &ErrUpdateVarBySurfaceInt64{
							VarName: varNameThis,
							Surface: n,
						}, []TokPos{sourcePosCall}
					}
				case utils.TypeBytes:
					b, ok := val.Value.([]byte)
					if !ok {
						return &ErrCallBytesAssert{
							VarName: varNameThis,
							Surface: val.Value,
						}, []TokPos{sourcePosCall}
					}
					_ = vm.allocVar(varNameThis, PUB_HEAP, int64(len(b)))
					ok = vm.updateVarBySurfaceBytesPub(varNameThis, b)
					if !ok {
						return &ErrUpdateVarBySurfaceBytes{
							VarName: varNameThis,
							Surface: b,
						}, []TokPos{sourcePosCall}
					}
				default:
					return &ErrTypeMismatch{
						Expected: "PUB_I64 or PUB_BYTES",
						Got:      fmt.Sprintf("%v", val.Type),
					}, []TokPos{sourcePosCall}
				}
			}
			// 隐私输出（加密）(第二次 commit)
			// 全部是 []byte
			encOutsFroCall := parseRes.SecondCommit
			for i, ct := range encOutsFroCall.EncryptedItems {
				varNameThis := fmt.Sprintf("__internal_%s_%d_priv_out_%d", funName, funCallIdx, i)
				_ = vm.allocVar(varNameThis, PRIV_HEAP, int64(len(ct)))
				ok := vm.updateVarBySurfaceBytesPriv(varNameThis, ct)
				if !ok {
					return &ErrUpdateVarBySurfaceBytes{
						VarName: varNameThis,
						Surface: ct,
					}, []TokPos{sourcePosCall}
				}
			}

			// 验证结果承诺（ISO）(第三次 commit)
			// 全部是 []byte
			exprOutsFroCall := parseRes.ThirdCommit
			for i, val := range exprOutsFroCall.HashValues {
				varNameThis := fmt.Sprintf("__internal_%s_%d_expr_%d", funName, funCallIdx, i)
				ptr := vm.allocVar(varNameThis, ISOLATED_HEAP, int64(len(val)))
				ok := vm.IsolatedMem.writeHeap(val[:], ptr)
				if !ok {
					return &ErrIsolationMemInaccessible{VarName: varNameThis}, []TokPos{sourcePosCall}
				}
			}

			// 读取 report 并加载到 IsolationHeap 中
			reportContent, err := os.ReadFile(result.RpPath)
			if err != nil {
				return &ErrReadFileFailed{
					Path:     result.RpPath,
					Detailed: fmt.Sprintf("Failed to read report file: %v", err),
				}, []TokPos{sourcePosCall}
			}

			// 载入
			varNameThis := fmt.Sprintf("__internal_%s_%d_report", funName, funCallIdx)
			ptr := vm.allocVar(varNameThis, ISOLATED_HEAP, int64(len(reportContent)))
			if !vm.IsolatedMem.writeHeap(reportContent, ptr) {
				return &ErrIsolationMemInaccessible{VarName: varNameThis}, []TokPos{sourcePosCall}
			}

			// 加载 proof 到 IsolationHeap 中
			proofContent, err := os.ReadFile(result.PfPath)
			if err != nil {
				return &ErrReadFileFailed{
					Path:     result.PfPath,
					Detailed: fmt.Sprintf("Failed to read proof file: %v", err),
				}, []TokPos{sourcePosCall}
			}
			// 载入
			varNameThis = fmt.Sprintf("__internal_%s_%d_proof", funName, funCallIdx)
			ptr = vm.allocVar(varNameThis, ISOLATED_HEAP, int64(len(proofContent)))
			if !vm.IsolatedMem.writeHeap(proofContent, ptr) {
				return &ErrIsolationMemInaccessible{VarName: varNameThis}, []TokPos{sourcePosCall}
			}

			// 加载 vkey 到 IsolationHeap 中
			vkeyContent, err := os.ReadFile(result.VkeyPath)
			if err != nil {
				return &ErrReadFileFailed{
					Path:     result.VkeyPath,
					Detailed: fmt.Sprintf("Failed to read vkey file: %v", err),
				}, []TokPos{sourcePosCall}
			}
			// 载入
			varNameThis = fmt.Sprintf("__internal_%s_%d_vkey", funName, funCallIdx)
			ptr = vm.allocVar(varNameThis, ISOLATED_HEAP, int64(len(vkeyContent)))
			if !vm.IsolatedMem.writeHeap(vkeyContent, ptr) {
				return &ErrIsolationMemInaccessible{VarName: varNameThis}, []TokPos{sourcePosCall}
			}

			vm.PC++
			vm.Lines++

		default:
			return &ErrUnknownOpcode{Opcode: int(ins.OpCode.Code)}, []TokPos{ins.OpCode.TokenPos}
		}

		if vm.TraceMode {
			// generate trace step
			varChange := vm.getVarsDiff()
			blockChange := vm.getBlocksDiff()

			// todo: notice priv and iso diff necessary?
			ts := TraceStep{
				Pub:           new(vm.Mem.getDiff(vm.PreMem)),
				Priv:          new(vm.PrivacyMem.getDiff(vm.PrePrivacyMem)),
				Iso:           new(vm.IsolatedMem.getDiff(vm.PreIsolatedMem)),
				VarsChanges:   varChange,
				BlocksChanges: blockChange,
			}
			vm.Traces[vm.Lines] = ts
		}
	}
	return nil, []TokPos{}
}

// DynamicInjectCode replaces the VM instruction stream at runtime.
func (vm *VM) DynamicInjectCode(codes []Code) {
	vm.Codes = codes
}

func (vm *VM) extractArithmeticToken(ins Code, position int64) (int64, error, []TokPos, bool) {
	thisType := ins.ArgType[position].Type
	var thisNum int64
	switch thisType {
	case PUB_I64:
		switch ins.IsArgSurface[position].IsSurface {
		case true:
			// 字面 PUB_I64
			thisNum = ins.ArgContent[position].ArgContentInt64IfSurface
		case false:
			// 变量 PUB_I64
			varName := ins.ArgContent[position].ArgContent
			var ok bool
			thisNum, ok = vm.getInt64VarPub(varName)
			if !ok {
				return 0, &ErrVarNotFound{Name: varName}, []TokPos{ins.ArgContent[position].TokenPos}, false
			}
		}
	case PUB_BYTES:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return 0, &ErrTypeMismatch{Expected: "PUB_I64", Got: "PUB_BYTES"}, []TokPos{ins.ArgContent[position].TokenPos}, false
	case PRIV_I64:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return 0, &ErrTypeMismatch{
			Expected: "PUB_I64",
			Got:      "PRIV_I64",
		}, []TokPos{ins.ArgContent[position].TokenPos}, false
	case PRIV_BYTES:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return 0, &ErrTypeMismatch{
			Expected: "PUB_I64",
			Got:      "PRIV_BYTES",
		}, []TokPos{ins.ArgContent[position].TokenPos}, false
	case ISO_I64:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return 0, &ErrTypeMismatch{
			Expected: "PUB_I64",
			Got:      "ISO_I64",
		}, []TokPos{ins.ArgContent[position].TokenPos}, false
	case ISO_BYTES:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return 0, &ErrTypeMismatch{
			Expected: "PUB_I64",
			Got:      "ISO_BYTES",
		}, []TokPos{ins.ArgContent[position].TokenPos}, false
	default:
		return 0, &ErrUnsupportedMemType{MemType: PtrKind(thisType)}, []TokPos{ins.ArgContent[position].TokenPos}, true
	}
	return thisNum, nil, nil, true
}

func (vm *VM) extractArithmeticTokenBytes(ins Code, position int64) ([]byte, error, []TokPos, bool) {
	thisType := ins.ArgType[position].Type
	var thisBytes []byte
	switch thisType {
	case PUB_I64:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return nil, &ErrTypeMismatch{Expected: "PUB_BYTES", Got: "PUB_I64"}, []TokPos{ins.ArgContent[position].TokenPos}, false
	case PUB_BYTES:
		switch ins.IsArgSurface[position].IsSurface {
		case true:
			// 字面 PUB_BYTES
			thisBytes = ins.ArgContent[position].ArgContentBytesIfSurface
		case false:
			// 变量 PUB_I64
			varName := ins.ArgContent[position].ArgContent
			var ok bool
			thisBytes, ok = vm.getBytesVarPub(varName)
			if !ok {
				return nil, &ErrVarNotFound{Name: varName}, []TokPos{ins.ArgContent[position].TokenPos}, false
			}
		}
	case PRIV_I64:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return nil, &ErrTypeMismatch{
			Expected: "PUB_BYTES",
			Got:      "PRIV_I64",
		}, []TokPos{ins.ArgContent[position].TokenPos}, false
	case PRIV_BYTES:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return nil, &ErrTypeMismatch{
			Expected: "PUB_BYTES",
			Got:      "PRIV_BYTES",
		}, []TokPos{ins.ArgContent[position].TokenPos}, false
	case ISO_I64:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return nil, &ErrTypeMismatch{
			Expected: "PUB_BYTES",
			Got:      "ISO_I64",
		}, []TokPos{ins.ArgContent[position].TokenPos}, false
	case ISO_BYTES:
		// （若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
		return nil, &ErrTypeMismatch{
			Expected: "PUB_BYTES",
			Got:      "ISO_BYTES",
		}, []TokPos{ins.ArgContent[position].TokenPos}, false
	default:
		return nil, &ErrUnsupportedMemType{MemType: PtrKind(thisType)}, []TokPos{ins.ArgContent[position].TokenPos}, true
	}
	return thisBytes, nil, nil, true
}

// allocVar 声明一个变量并分配栈空间，返回指针; size only be needed for heap
func (vm *VM) allocVar(name string, memType PtrKind, size int64) Ptr {
	if _, exists := vm.Vars[name]; !exists {
		var ptr Ptr

		switch memType {
		case PUB_STACK:
			ptr = vm.Mem.allocStack()
		case PUB_HEAP:
			ptr = vm.Mem.allocHeap(size)
		case PRIV_STACK:
			// 隐私内存由调用者提供，不支持 VM 层更新，支持在外部函数中获取副本可变性
			ptr = vm.PrivacyMem.allocStack()
		case PRIV_HEAP:
			// 隐私内存由调用者提供，不支持 VM 层更新，支持在外部函数中获取副本可变性
			ptr = vm.PrivacyMem.allocHeap(size)
		case ISOLATED_STACK:
			ptr = vm.IsolatedMem.allocStack()
		case ISOLATED_HEAP:
			ptr = vm.IsolatedMem.allocHeap(size)
		default:
			panic(fmt.Sprintf("unsupported mem type: %v", memType))
		}
		vm.Vars[name] = ptr
		return ptr
	}
	return vm.Vars[name] // 已存在则返回原指针
}

// getInt64VarPub 获取 Stack 变量值（int64）
func (vm *VM) getInt64VarPub(name string) (int64, bool) {
	ptr, ok := vm.Vars[name]
	if !ok || ptr.Kind != PUB_STACK {
		return 0, false
	}
	return vm.Mem.readStack(ptr)
}

// getInt64VarPriv 获取隐私内存变量值（int64）
func (vm *VM) getInt64VarPriv(name string) (int64, bool) {
	ptr, ok := vm.Vars[name]
	if !ok || ptr.Kind != PRIV_STACK {
		return 0, false
	}
	return vm.PrivacyMem.readStack(ptr)
}

// getBytesVarPub 获取 Heap 变量值（[]byte）
func (vm *VM) getBytesVarPub(name string) ([]byte, bool) {
	ptr, ok := vm.Vars[name]
	if !ok || ptr.Kind != PUB_HEAP {
		return nil, false
	}
	return vm.Mem.readHeap(ptr)
}

// getBytesVarPriv 获取隐私内存变量值（[]byte）
func (vm *VM) getBytesVarPriv(name string) ([]byte, bool) {
	ptr, ok := vm.Vars[name]
	if !ok || ptr.Kind != PRIV_HEAP {
		return nil, false
	}
	return vm.PrivacyMem.readHeap(ptr)
}

/*
// updateVarByIdentifier 设置变量值
func (vm *VM) updateVarByIdentifier(name string, valIdentifier string) bool {
	targetPtr, ok := vm.Vars[name]
	if !ok {
		return false
	}
	dataPtr, ok := vm.Vars[valIdentifier]
	if !ok {
		return false
	}

	if targetPtr.Kind != dataPtr.Kind {
		return false
	}

	switch dataPtr.Kind {
	case PUB_STACK:
		data, ok := vm.Mem.readStack(dataPtr)
		if !ok {
			return false
		}
		return vm.Mem.writeStack(data, targetPtr)
	case PUB_HEAP:
		data, ok := vm.Mem.readHeap(dataPtr)
		if !ok {
			return false
		}
		return vm.Mem.writeHeap(data, targetPtr)
	case PRIV_STACK:
		// 隐私内存不支持映射到公共内存
		return false
	case PRIV_HEAP:
		// 隐私内存不支持映射到公共内存
		return false
	case ISOLATED_STACK:
		// 隔离内存不支持高级封装
		return false
	default:
		panic(fmt.Sprintf("unsupported ptr kind: %v", dataPtr.Kind))
	}
}
*/

func (vm *VM) updateVarBySurfaceInt64Pub(name string, i int64) bool {
	ptr, ok := vm.Vars[name]
	if !ok {
		return false
	}
	if ptr.Kind != PUB_STACK {
		return false
	}

	return vm.Mem.writeStack(i, ptr)
}

func (vm *VM) updateVarBySurfaceBytesPub(name string, data []byte) bool {
	ptr, ok := vm.Vars[name]
	if !ok {
		return false
	}
	if ptr.Kind != PUB_HEAP {
		return false
	}

	return vm.Mem.writeHeap(data, ptr)
}

func (vm *VM) updateVarBySurfaceInt64Priv(name string, i int64) bool {
	ptr, ok := vm.Vars[name]
	if !ok {
		return false
	}
	if ptr.Kind != PRIV_STACK {
		return false
	}

	return vm.PrivacyMem.writeStack(i, ptr)
}

func (vm *VM) updateVarBySurfaceBytesPriv(name string, data []byte) bool {
	ptr, ok := vm.Vars[name]
	if !ok {
		return false
	}
	if ptr.Kind != PRIV_HEAP {
		return false
	}

	return vm.PrivacyMem.writeHeap(data, ptr)
}

// dropVar 删除变量并释放对应的栈/堆内存
func (vm *VM) dropVar(name string) error {
	ptr, ok := vm.Vars[name]
	if !ok {
		return &ErrVarNotFound{Name: name}
	}
	switch ptr.Kind {
	case PUB_STACK, PUB_HEAP:
		vm.Mem.free(ptr)
	case PRIV_STACK, PRIV_HEAP:
		vm.PrivacyMem.free(ptr)
	case ISOLATED_STACK, ISOLATED_HEAP:
		// Isolated memory is owned by the VM runtime and is not freed here.
	default:
		return &ErrUnsupportedMemType{MemType: ptr.Kind}
	}
	delete(vm.Vars, name)
	return nil
}

func (vm *VM) getVarsDiff() []VarsDiff {
	var diff []VarsDiff
	for name, addr := range vm.Vars {
		pre, exists := vm.PreVars[name]
		if !exists || addr != pre {
			diff = append(diff, VarsDiff{
				Name: name,
				Pre:  pre,
				Now:  addr,
			})
		}
	}
	return diff
}

func (vm *VM) applyVarsDiff(diff []VarsDiff) {
	for _, d := range diff {
		vm.Vars[d.Name] = d.Now
	}
}

func (vm *VM) copyVars() map[string]Ptr {
	newVars := make(map[string]Ptr, len(vm.Vars))
	for name, addr := range vm.Vars {
		newVars[name] = addr
	}
	return newVars
}

func (vm *VM) getBlocksDiff() []BlocksDiff {
	var diff []BlocksDiff
	for label, block := range vm.Blocks {
		pre, exists := vm.PreBlocks[label]
		if !exists || block != pre {
			diff = append(diff, BlocksDiff{
				Label: label,
				Pre:   pre,
				Now:   block,
			})
		}
	}
	return diff
}

func (vm *VM) applyBlocksDiff(diff []BlocksDiff) {
	for _, d := range diff {
		vm.Blocks[d.Label] = d.Now
	}
}

func (vm *VM) copyBlocks() map[int64]Block {
	newBlocks := make(map[int64]Block, len(vm.Blocks))
	for label, block := range vm.Blocks {
		newBlocks[label] = block
	}
	return newBlocks
}
