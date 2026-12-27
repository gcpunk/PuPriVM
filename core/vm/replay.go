package vm

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

func NewReplayVM(
	code []Code,
	debugMode bool,
	traceMode bool,
	env *Environment,
	pubIn PublicInput,
	privIn PrivateInput,
	privInExpr []PrivateInputExpr,
) *VM {
	return &VM{
		Codes:       code,
		DebugMode:   debugMode,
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

// Replay 回放 VM 执行轨迹, 需要一个新 VM 实例和一个新内存状态, 返回不一致错误类型和错误位置
func (vm *VM) Replay() (error, []TokPos) {
	if !vm.TraceMode {
		return nil, []TokPos{}
	}

	if initial, ok := vm.Traces[0]; ok {
		if initial.Pub == nil || initial.Priv == nil || initial.Iso == nil {
			return fmt.Errorf("incomplete initial trace step"), []TokPos{}
		}
		vm.Mem.applyDiff(*initial.Pub)
		vm.PrivacyMem.applyDiff(*initial.Priv)
		vm.IsolatedMem.applyDiff(*initial.Iso)
		vm.applyVarsDiff(initial.VarsChanges)
		vm.applyBlocksDiff(initial.BlocksChanges)
		vm.inputsLoaded = true
	} else if err, positions := vm.loadInputs(); err != nil {
		return err, positions
	}

	// todo: notice priv and iso diff necessary?

	for vm.PC < int64(len(vm.Codes)) {
		ins := vm.Codes[vm.PC]
		if err, positions := validateInstruction(ins); err != nil {
			return err, positions
		}
		traceIndex := vm.Lines + 1
		trace, ok := vm.Traces[traceIndex]
		if !ok {
			return fmt.Errorf("missing trace step %d", traceIndex), []TokPos{ins.OpCode.TokenPos}
		}
		if trace.Pub == nil || trace.Priv == nil || trace.Iso == nil {
			return fmt.Errorf("incomplete trace step %d", traceIndex), []TokPos{ins.OpCode.TokenPos}
		}

		switch ins.OpCode.Code {
		case OP_READ:
			// todo：复杂度原因暂时禁用 RW 操作

			vm.PC++
			vm.Lines++

		case OP_INPUT:
			// 开头标志性语句，无实际语义

			vm.PC++
			vm.Lines++

		case OP_WRITE:
			// todo：复杂度原因暂时禁用 RW 操作

			vm.PC++
			vm.Lines++

		case OP_OUTPUT:
			// 公共输出由重放计算逻辑保证，隐私输出由 zkp 保证
			// 这里需要确认上一步（还没有output的line）的输出变量和写入的是否一样

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			// output 放在 iso，此处不是应该先不同步吗？
			vm.IsolatedMem.applyDiff(*trace.Iso)

			for idx, origVar := range ins.ArgContent {
				nicknameVar := fmt.Sprintf("%v%d", INTERNAL_PUB_VAR_OUT_SIGN, idx)
				memType := ins.ArgType[idx].Type

				switch memType {
				case PUB_I64:
					// 获取实际输出
					ptr := vm.Vars[nicknameVar]
					actualCont, ok := vm.IsolatedMem.readStackOnlyForReplay(ptr)
					if !ok {
						return &ErrIsolationMemInaccessible{VarName: nicknameVar}, []TokPos{ins.ArgContent[idx].TokenPos}
					}

					// 获取预期输出,这里还是上一行的内存
					origCont, ok := vm.getInt64VarPub(origVar.ArgContent)
					if !ok {
						return &ErrPublicMemInaccessible{VarName: origVar.ArgContent}, []TokPos{ins.ArgContent[idx].TokenPos}
					}

					if actualCont != origCont {
						return &ErrActualAndOriginOutputMismatchedI64{
							OrigVarName:      origVar.ArgContent,
							ActualOutVarName: nicknameVar,
							OrigVal:          origCont,
							ActualVal:        actualCont,
						}, []TokPos{ins.ArgContent[idx].TokenPos}
					}
				case PUB_BYTES:
					// 获取实际输出
					ptr := vm.Vars[nicknameVar]
					actualCont, ok := vm.IsolatedMem.readHeapOnlyForReplay(ptr)
					if !ok {
						return &ErrIsolationMemInaccessible{VarName: nicknameVar}, []TokPos{ins.ArgContent[idx].TokenPos}
					}

					// 获取预期输出,这里还是上一行的内存
					origCont, ok := vm.getBytesVarPub(origVar.ArgContent)
					if !ok {
						return &ErrPublicMemInaccessible{VarName: origVar.ArgContent}, []TokPos{ins.ArgContent[idx].TokenPos}
					}

					if !bytes.Equal(origCont, actualCont) {
						return &ErrActualAndOriginOutputMismatchedBytes{
							OrigVarName:      origVar.ArgContent,
							ActualOutVarName: nicknameVar,
							OrigVal:          origCont,
							ActualVal:        actualCont,
						}, []TokPos{ins.ArgContent[idx].TokenPos}
					}
				case PRIV_I64:
					// 不可返回（若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrOutputIsPrivMem{
						VarName:   origVar.ArgContent,
						ReturnIdx: idx,
					}, []TokPos{origVar.TokenPos}
				case PRIV_BYTES:
					// 不可返回（若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrOutputIsPrivMem{
						VarName:   origVar.ArgContent,
						ReturnIdx: idx,
					}, []TokPos{origVar.TokenPos}
				case ISO_I64:
					// 作为返回类型，在返回内存中，不能返回自身（若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrOutputIsIsoMem{
						VarName:   origVar.ArgContent,
						ReturnIdx: idx,
					}, []TokPos{origVar.TokenPos}
				case ISO_BYTES:
					// 作为返回类型，在返回内存中，不能返回自身（若编译期无误，这里永远不会到达，写这里违背了编译期严格确定类型和内存问题的原则，但起到消除警告的作用）
					return &ErrOutputIsIsoMem{
						VarName:   origVar.ArgContent,
						ReturnIdx: idx,
					}, []TokPos{origVar.TokenPos}
				default:
					return &ErrUnsupportedMemType{MemType: PtrKind(memType)}, []TokPos{origVar.TokenPos}
				}
			}

			vm.PC++
			vm.Lines++

		case OP_ALLOC:
			// 纯内存变更, 不处理

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			vm.PC++
			vm.Lines++

		case OP_UPDATE:
			// 纯内存变更, 不处理

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			vm.PC++
			vm.Lines++

		case OP_DROP:
			// 纯内存变更, 不处理

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			if err := vm.dropVar(ins.ArgContent[0].ArgContent); err != nil {
				return err, []TokPos{ins.ArgContent[0].TokenPos}
			}
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			vm.PC++
			vm.Lines++

		case OP_ADD:
			// replay add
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

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			// verify that replay res and given res are the same
			resVarName := ins.ArgContent[2].ArgContent
			givenSum, ok := vm.getInt64VarPub(resVarName) // 已经进入下一行内存了，所以这里获取和是合法的
			if !ok || givenSum != res {
				return &ErrArithmetic{Operation: "add", Err: errors.New("add result not match")}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_SUB:
			// replay sub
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

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			// verify that replay res and given res are the same
			resVarName := ins.ArgContent[2].ArgContent
			givenRes, ok := vm.getInt64VarPub(resVarName) // 已经进入下一行内存了，所以这里获取和是合法的
			if !ok || givenRes != res {
				return &ErrArithmetic{Operation: "sub", Err: errors.New("sub result not match")}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_MUL:
			// replay mul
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

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			// verify that replay res and given res are the same
			resVarName := ins.ArgContent[2].ArgContent
			givenRes, ok := vm.getInt64VarPub(resVarName) // 已经进入下一行内存了，所以这里获取和是合法的
			if !ok || givenRes != res {
				return &ErrArithmetic{Operation: "mul", Err: errors.New("mul result not match")}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_DIV:
			// replay div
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

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			// verify that replay res and given res are the same
			resVarName := ins.ArgContent[2].ArgContent
			givenRes, ok := vm.getInt64VarPub(resVarName) // 已经进入下一行内存了，所以这里获取和是合法的
			if !ok || givenRes != res {
				return &ErrArithmetic{Operation: "div", Err: errors.New("div result not match")}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_EQ_INT:
			// replay eq int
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

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			// verify that replay res and given res are the same
			resVarName := ins.ArgContent[2].ArgContent
			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_EQ_BYTES:
			// replay eq bytes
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

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			// verify that replay res and given res are the same
			resVarName := ins.ArgContent[2].ArgContent
			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_LARGE_INT:
			// replay large int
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

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			// verify that replay res and given res are the same
			resVarName := ins.ArgContent[2].ArgContent
			ok = vm.updateVarBySurfaceInt64Pub(resVarName, res)
			if !ok {
				return &ErrVarNotFound{Name: resVarName}, []TokPos{ins.ArgContent[2].TokenPos}
			}

			vm.PC++
			vm.Lines++

		case OP_JMP:
			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.Mem.applyDiff(*trace.Pub)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			labelSign := ins.ArgContent[0].ArgContentInt64IfSurface

			tgtBlock, ok := vm.Blocks[labelSign]
			if !ok {
				return &ErrLabelNotFound{Label: labelSign}, []TokPos{ins.ArgContent[0].TokenPos}
			}
			if tgtBlock.BeginPC < 0 {
				return &ErrBlockLabelInvalid{
					Label:  labelSign,
					Reason: "invalid begin pc, should be > 0",
				}, []TokPos{ins.ArgContent[0].TokenPos}
			}
			if tgtBlock.EndPC < 0 {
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
			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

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
			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)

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

			vm.applyBlocksDiff(trace.BlocksChanges)
			ranBlock := vm.Blocks[labelSign]

			if ranBlock != block {
				return &ErrBlockRecordMismatched{
					Ran:       ranBlock,
					Actual:    block,
					LabelSign: labelSign,
				}, []TokPos{ins.ArgContent[0].TokenPos}
			}

			vm.PC = endPC + 2 // 跳过 block body 和 end，到达 end 后一条指令
			vm.Lines++

		case OP_END:
			// 理论上不可能到达这个位置
			// 因为已经在 OP_BEGIN 处理
			return &ErrUnexpectedEnd{Label: ins.ArgContent[0].ArgContentInt64IfSurface}, []TokPos{ins.ArgContent[0].TokenPos}

		case OP_CALL_RS:
			// 此处个数不定，为了简化，出错位置统一定位在 call... 关键字
			sourcePosCall := ins.OpCode.TokenPos

			// 匹配 "__internal_数字" 在字符串末尾, 这是编译器用于判定统一函数调用次数
			re := regexp.MustCompile(`__internal_(\d+)$`)
			matches := re.FindStringSubmatch(string(ins.ArgContent[0].ArgContentBytesIfSurface))

			if len(matches) < 2 {
				// 没有匹配到，返回原字符串和错误
				return &ErrFuncNameInvalid{Name: string(ins.ArgContent[0].ArgContentBytesIfSurface)}, []TokPos{sourcePosCall}
			}

			// 提取数字
			funCallIdx, err := strconv.Atoi(matches[1])
			if err != nil || funCallIdx > 127 {
				return &ErrFuncNameInvalid{Name: string(ins.ArgContent[0].ArgContentBytesIfSurface)}, []TokPos{sourcePosCall}
			}

			// 删除后缀，返回剩余部分
			funName := re.ReplaceAllString(string(ins.ArgContent[0].ArgContentBytesIfSurface), "")

			if vm.Env == nil || vm.Env.VerifyRS == nil {
				return fmt.Errorf("RS function verifier is unavailable"), []TokPos{sourcePosCall}
			}
			err = vm.Env.VerifyRS(funName, int8(funCallIdx))
			if err != nil {
				return &ErrVerifyRS{
					FunName: funName,
					Idx:     int8(funCallIdx),
					Err:     err,
				}, []TokPos{
					sourcePosCall,
				}
			}

			vm.PrivacyMem.applyDiff(*trace.Priv)
			vm.Mem.applyDiff(*trace.Pub)
			vm.IsolatedMem.applyDiff(*trace.Iso)
			vm.applyVarsDiff(trace.VarsChanges)
			vm.applyBlocksDiff(trace.BlocksChanges)

			vm.PC++
			vm.Lines++
		case OP_CALL_C:
			// todo 忽略
			vm.PC++
			vm.Lines++

		case OP_CALL_CPP:
			// todo 忽略
			vm.PC++
			vm.Lines++

		default:
			return &ErrUnknownOpcode{Opcode: int(ins.OpCode.Code)}, []TokPos{ins.OpCode.TokenPos}
		}
	}

	return nil, []TokPos{}
}
