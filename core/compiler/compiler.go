package compiler

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"axe-cr/core/vm"
)

// CompileError reports a source error with a one-based line and column.
type CompileError struct {
	Position vm.TokPos
	Message  string
}

func (e *CompileError) Error() string {
	return fmt.Sprintf("line %d, column %d: %s", e.Position.Line, e.Position.Col, e.Message)
}

func compileError(input token, format string, args ...any) *CompileError {
	return &CompileError{
		Position: input.pos,
		Message:  fmt.Sprintf(format, args...),
	}
}

type token struct {
	text   string
	quoted bool
	pos    vm.TokPos
}

type variable struct {
	argType     vm.ArgT
	memType     vm.PtrKind
	runtimeName string
}

type compiler struct {
	variables  map[string]variable
	inputSlots map[string]struct{}
	output     bool
}

var callNamePattern = regexp.MustCompile(`^.+__internal_[0-9]+$`)

var memoryTypes = map[string]struct {
	argType vm.ArgT
	memType vm.PtrKind
	heap    bool
}{
	"pub_i64":   {argType: vm.PUB_I64, memType: vm.PUB_STACK},
	"pub_bytes": {argType: vm.PUB_BYTES, memType: vm.PUB_HEAP, heap: true},
	"priv_i64":  {argType: vm.PRIV_I64, memType: vm.PRIV_STACK},
	"priv_bytes": {
		argType: vm.PRIV_BYTES,
		memType: vm.PRIV_HEAP,
		heap:    true,
	},
	"iso_i64":   {argType: vm.ISO_I64, memType: vm.ISOLATED_STACK},
	"iso_bytes": {argType: vm.ISO_BYTES, memType: vm.ISOLATED_HEAP, heap: true},
}

var integerOperations = map[string]vm.Op{
	"add":       vm.OP_ADD,
	"sub":       vm.OP_SUB,
	"mul":       vm.OP_MUL,
	"div":       vm.OP_DIV,
	"eq_int":    vm.OP_EQ_INT,
	"large_int": vm.OP_LARGE_INT,
}

// Compile translates the line-oriented VM assembly DSL into VM instructions.
func Compile(source string) ([]vm.Code, error) {
	c := compiler{
		variables:  make(map[string]variable),
		inputSlots: make(map[string]struct{}),
	}
	lines := strings.Split(source, "\n")
	code := make([]vm.Code, 0, len(lines))

	for lineIndex, line := range lines {
		tokens, err := tokenize(line, int64(lineIndex+1))
		if err != nil {
			return nil, err
		}
		if len(tokens) == 0 {
			continue
		}
		if c.output {
			return nil, compileError(tokens[0], "output must be the final instruction")
		}

		instruction, isOutput, err := c.compileLine(tokens)
		if err != nil {
			return nil, err
		}
		code = append(code, instruction)
		if isOutput {
			c.output = true
		}
	}
	if err := validateControlFlow(code); err != nil {
		return nil, err
	}
	return code, nil
}

func (c *compiler) compileLine(tokens []token) (vm.Code, bool, error) {
	opToken := tokens[0]
	switch opToken.text {
	case "input":
		if len(tokens) == 1 {
			return vm.Code{OpCode: vm.OpWrap{Code: vm.OP_INPUT, TokenPos: opToken.pos}}, false, nil
		}
		return c.compileInput(tokens)

	case "alloc":
		return c.compileAlloc(tokens)
	case "update":
		return c.compileUpdate(tokens)
	case "drop":
		return c.compileDrop(tokens)
	case "output":
		return c.compileOutput(tokens)
	case "if":
		return c.compileIf(tokens)
	case "jmp", "begin", "end":
		return c.compileLabelInstruction(tokens)
	case "eq_bytes":
		return c.compileByteEquality(tokens)
	case "call_rs":
		return c.compileCallRS(tokens)
	default:
		if op, ok := integerOperations[opToken.text]; ok {
			return c.compileIntegerOperation(tokens, op)
		}
		return vm.Code{}, false, compileError(opToken, "unknown instruction %q", opToken.text)
	}
}

func (c *compiler) compileInput(tokens []token) (vm.Code, bool, error) {
	if err := requireArity(tokens, 4, 4); err != nil {
		return vm.Code{}, false, err
	}
	name := tokens[1]
	if err := requireIdentifier(name); err != nil {
		return vm.Code{}, false, err
	}
	if strings.HasPrefix(name.text, "__internal_") {
		return vm.Code{}, false, compileError(name, "input names with the __internal_ prefix are reserved")
	}
	if _, exists := c.variables[name.text]; exists {
		return vm.Code{}, false, compileError(name, "variable %q is already declared", name.text)
	}
	inputType, ok := memoryTypes[tokens[2].text]
	if !ok || (inputType.memType != vm.PUB_STACK &&
		inputType.memType != vm.PUB_HEAP &&
		inputType.memType != vm.PRIV_STACK &&
		inputType.memType != vm.PRIV_HEAP) {
		return vm.Code{}, false, compileError(tokens[2], "input type must be pub_i64, pub_bytes, priv_i64, or priv_bytes")
	}
	index, err := parseInteger(tokens[3])
	if err != nil {
		return vm.Code{}, false, err
	}
	if index < 0 {
		return vm.Code{}, false, compileError(tokens[3], "input index cannot be negative")
	}
	indexValue, err := strconv.Atoi(tokens[3].text)
	if err != nil {
		return vm.Code{}, false, compileError(tokens[3], "input index is out of range")
	}

	var prefix string
	switch inputType.memType {
	case vm.PUB_STACK:
		prefix = vm.INTERNAL_PUB_I64_VAR_IN_SIGN
	case vm.PUB_HEAP:
		prefix = vm.INTERNAL_PUB_BYTES_VAR_IN_SIGN
	case vm.PRIV_STACK:
		prefix = vm.INTERNAL_PRIV_I64_VAR_IN_SIGN
	case vm.PRIV_HEAP:
		prefix = vm.INTERNAL_PRIV_BYTES_VAR_IN_SIGN
	}
	slot := prefix + strconv.Itoa(indexValue)
	if _, exists := c.inputSlots[slot]; exists {
		return vm.Code{}, false, compileError(tokens[3], "input slot %s is already declared", slot)
	}
	c.inputSlots[slot] = struct{}{}
	c.variables[name.text] = variable{
		argType:     inputType.argType,
		memType:     inputType.memType,
		runtimeName: slot,
	}
	return vm.Code{OpCode: vm.OpWrap{Code: vm.OP_INPUT, TokenPos: tokens[0].pos}}, false, nil
}

func (c *compiler) compileAlloc(tokens []token) (vm.Code, bool, error) {
	if err := requireArity(tokens, 3, 4); err != nil {
		return vm.Code{}, false, err
	}
	name := tokens[1]
	if err := requireIdentifier(name); err != nil {
		return vm.Code{}, false, err
	}
	if _, exists := c.variables[name.text]; exists {
		return vm.Code{}, false, compileError(name, "variable %q is already allocated", name.text)
	}
	if strings.HasPrefix(name.text, "__internal_") {
		return vm.Code{}, false, compileError(name, "variable names with the __internal_ prefix are reserved")
	}
	memType, ok := memoryTypes[tokens[2].text]
	if !ok {
		return vm.Code{}, false, compileError(tokens[2], "unknown memory type %q", tokens[2].text)
	}
	if memType.heap && len(tokens) != 4 {
		return vm.Code{}, false, compileError(tokens[2], "heap allocation requires a size")
	}
	if !memType.heap && len(tokens) != 3 {
		return vm.Code{}, false, compileError(tokens[3], "stack allocation does not take a size")
	}

	size := int64(0)
	if memType.heap {
		var err error
		size, err = parseInteger(tokens[3])
		if err != nil {
			return vm.Code{}, false, err
		}
		if size < 0 {
			return vm.Code{}, false, compileError(tokens[3], "heap allocation size cannot be negative")
		}
		if size > int64(^uint(0)>>1) {
			return vm.Code{}, false, compileError(tokens[3], "heap allocation size is out of range")
		}
	}

	instruction := vm.Code{OpCode: vm.OpWrap{Code: vm.OP_ALLOC, TokenPos: tokens[0].pos}}
	appendOperand(&instruction, vm.PUB_I64, false, vm.ArgContWrap{ArgContent: name.text}, name.pos)
	appendOperand(&instruction, vm.PUB_I64, true, vm.ArgContWrap{ArgContentInt64IfSurface: int64(memType.memType)}, tokens[2].pos)
	appendOperand(&instruction, vm.PUB_I64, true, vm.ArgContWrap{ArgContentInt64IfSurface: size}, sizePosition(tokens, memType.heap))

	c.variables[name.text] = variable{argType: memType.argType, memType: memType.memType, runtimeName: name.text}
	return instruction, false, nil
}

func sizePosition(tokens []token, hasSize bool) vm.TokPos {
	if hasSize {
		return tokens[3].pos
	}
	return tokens[2].pos
}

func (c *compiler) compileUpdate(tokens []token) (vm.Code, bool, error) {
	if err := requireArity(tokens, 3, 3); err != nil {
		return vm.Code{}, false, err
	}
	if err := requireIdentifier(tokens[1]); err != nil {
		return vm.Code{}, false, err
	}
	target, ok := c.variables[tokens[1].text]
	if !ok {
		return vm.Code{}, false, compileError(tokens[1], "variable %q is not allocated", tokens[1].text)
	}
	if target.memType != vm.PUB_STACK && target.memType != vm.PUB_HEAP {
		return vm.Code{}, false, compileError(tokens[1], "only public variables can be updated")
	}

	value, err := c.parseOperand(tokens[2], target.argType)
	if err != nil {
		return vm.Code{}, false, err
	}
	instruction := vm.Code{OpCode: vm.OpWrap{Code: vm.OP_UPDATE, TokenPos: tokens[0].pos}}
	appendOperand(&instruction, target.argType, false, vm.ArgContWrap{ArgContent: target.runtimeName}, tokens[1].pos)
	appendOperand(&instruction, value.argType, value.surface, value.content, tokens[2].pos)
	return instruction, false, nil
}

func (c *compiler) compileDrop(tokens []token) (vm.Code, bool, error) {
	if err := requireArity(tokens, 2, 2); err != nil {
		return vm.Code{}, false, err
	}
	if err := requireIdentifier(tokens[1]); err != nil {
		return vm.Code{}, false, err
	}
	target, ok := c.variables[tokens[1].text]
	if !ok {
		return vm.Code{}, false, compileError(tokens[1], "variable %q is not allocated", tokens[1].text)
	}
	instruction := vm.Code{OpCode: vm.OpWrap{Code: vm.OP_DROP, TokenPos: tokens[0].pos}}
	appendOperand(&instruction, target.argType, false, vm.ArgContWrap{ArgContent: target.runtimeName}, tokens[1].pos)
	delete(c.variables, tokens[1].text)
	return instruction, false, nil
}

func (c *compiler) compileOutput(tokens []token) (vm.Code, bool, error) {
	if err := requireArity(tokens, 2, -1); err != nil {
		return vm.Code{}, false, err
	}
	instruction := vm.Code{OpCode: vm.OpWrap{Code: vm.OP_OUTPUT, TokenPos: tokens[0].pos}}
	for _, name := range tokens[1:] {
		if err := requireIdentifier(name); err != nil {
			return vm.Code{}, false, err
		}
		value, ok := c.variables[name.text]
		if !ok {
			return vm.Code{}, false, compileError(name, "variable %q is not allocated", name.text)
		}
		if value.memType != vm.PUB_STACK && value.memType != vm.PUB_HEAP {
			return vm.Code{}, false, compileError(name, "only public variables can be output")
		}
		appendOperand(&instruction, value.argType, false, vm.ArgContWrap{ArgContent: value.runtimeName}, name.pos)
	}
	return instruction, true, nil
}

func (c *compiler) compileIntegerOperation(tokens []token, op vm.Op) (vm.Code, bool, error) {
	if err := requireArity(tokens, 4, 4); err != nil {
		return vm.Code{}, false, err
	}
	left, err := c.parseOperand(tokens[1], vm.PUB_I64)
	if err != nil {
		return vm.Code{}, false, err
	}
	right, err := c.parseOperand(tokens[2], vm.PUB_I64)
	if err != nil {
		return vm.Code{}, false, err
	}
	if op == vm.OP_DIV && right.surface && right.content.ArgContentInt64IfSurface == 0 {
		return vm.Code{}, false, compileError(tokens[2], "division by zero")
	}
	if err := requireIdentifier(tokens[3]); err != nil {
		return vm.Code{}, false, err
	}
	result, ok := c.variables[tokens[3].text]
	if !ok {
		return vm.Code{}, false, compileError(tokens[3], "result variable %q is not allocated", tokens[3].text)
	}
	if result.memType != vm.PUB_STACK {
		return vm.Code{}, false, compileError(tokens[3], "integer operation result must be a public int64 variable")
	}

	instruction := vm.Code{OpCode: vm.OpWrap{Code: op, TokenPos: tokens[0].pos}}
	appendOperand(&instruction, left.argType, left.surface, left.content, tokens[1].pos)
	appendOperand(&instruction, right.argType, right.surface, right.content, tokens[2].pos)
	appendOperand(&instruction, result.argType, false, vm.ArgContWrap{ArgContent: result.runtimeName}, tokens[3].pos)
	return instruction, false, nil
}

func (c *compiler) compileByteEquality(tokens []token) (vm.Code, bool, error) {
	if err := requireArity(tokens, 4, 4); err != nil {
		return vm.Code{}, false, err
	}
	left, err := c.parseOperand(tokens[1], vm.PUB_BYTES)
	if err != nil {
		return vm.Code{}, false, err
	}
	right, err := c.parseOperand(tokens[2], vm.PUB_BYTES)
	if err != nil {
		return vm.Code{}, false, err
	}
	if err := requireIdentifier(tokens[3]); err != nil {
		return vm.Code{}, false, err
	}
	result, ok := c.variables[tokens[3].text]
	if !ok {
		return vm.Code{}, false, compileError(tokens[3], "result variable %q is not allocated", tokens[3].text)
	}
	if result.memType != vm.PUB_STACK {
		return vm.Code{}, false, compileError(tokens[3], "byte comparison result must be a public int64 variable")
	}

	instruction := vm.Code{OpCode: vm.OpWrap{Code: vm.OP_EQ_BYTES, TokenPos: tokens[0].pos}}
	appendOperand(&instruction, left.argType, left.surface, left.content, tokens[1].pos)
	appendOperand(&instruction, right.argType, right.surface, right.content, tokens[2].pos)
	appendOperand(&instruction, result.argType, false, vm.ArgContWrap{ArgContent: result.runtimeName}, tokens[3].pos)
	return instruction, false, nil
}

func (c *compiler) compileIf(tokens []token) (vm.Code, bool, error) {
	if err := requireArity(tokens, 3, 3); err != nil {
		return vm.Code{}, false, err
	}
	condition, err := c.parseOperand(tokens[1], vm.PUB_I64)
	if err != nil {
		return vm.Code{}, false, err
	}
	if condition.surface &&
		condition.content.ArgContentInt64IfSurface != 0 &&
		condition.content.ArgContentInt64IfSurface != 1 {
		return vm.Code{}, false, compileError(tokens[1], "if condition must be 0 or 1")
	}
	label, err := parseInteger(tokens[2])
	if err != nil {
		return vm.Code{}, false, err
	}
	instruction := vm.Code{OpCode: vm.OpWrap{Code: vm.OP_IF, TokenPos: tokens[0].pos}}
	appendOperand(&instruction, condition.argType, condition.surface, condition.content, tokens[1].pos)
	appendOperand(&instruction, vm.PUB_I64, true, vm.ArgContWrap{ArgContentInt64IfSurface: label}, tokens[2].pos)
	return instruction, false, nil
}

func (c *compiler) compileLabelInstruction(tokens []token) (vm.Code, bool, error) {
	if err := requireArity(tokens, 2, 2); err != nil {
		return vm.Code{}, false, err
	}
	label, err := parseInteger(tokens[1])
	if err != nil {
		return vm.Code{}, false, err
	}
	op := map[string]vm.Op{
		"jmp":   vm.OP_JMP,
		"begin": vm.OP_BEGIN,
		"end":   vm.OP_END,
	}[tokens[0].text]
	instruction := vm.Code{OpCode: vm.OpWrap{Code: op, TokenPos: tokens[0].pos}}
	appendOperand(&instruction, vm.PUB_I64, true, vm.ArgContWrap{ArgContentInt64IfSurface: label}, tokens[1].pos)
	return instruction, false, nil
}

func (c *compiler) compileCallRS(tokens []token) (vm.Code, bool, error) {
	if err := requireArity(tokens, 2, -1); err != nil {
		return vm.Code{}, false, err
	}
	function := tokens[1]
	if function.quoted || !callNamePattern.MatchString(function.text) {
		return vm.Code{}, false, compileError(function, "expected a function name ending in __internal_<index>")
	}
	indexStart := strings.LastIndex(function.text, "__internal_") + len("__internal_")
	callIndex, err := strconv.Atoi(function.text[indexStart:])
	if err != nil || callIndex > 127 {
		return vm.Code{}, false, compileError(function, "function call index must be between 0 and 127")
	}
	instruction := vm.Code{OpCode: vm.OpWrap{Code: vm.OP_CALL_RS, TokenPos: tokens[0].pos}}
	appendOperand(
		&instruction,
		vm.PUB_BYTES,
		true,
		vm.ArgContWrap{ArgContentBytesIfSurface: []byte(function.text)},
		function.pos,
	)
	for _, argument := range tokens[2:] {
		if err := requireIdentifier(argument); err != nil {
			return vm.Code{}, false, err
		}
		value, ok := c.variables[argument.text]
		if !ok {
			return vm.Code{}, false, compileError(argument, "variable %q is not allocated", argument.text)
		}
		if value.argType != vm.PUB_I64 && value.argType != vm.PUB_BYTES &&
			value.argType != vm.PRIV_I64 && value.argType != vm.PRIV_BYTES {
			return vm.Code{}, false, compileError(argument, "RS calls cannot accept isolated variables")
		}
		appendOperand(&instruction, value.argType, false, vm.ArgContWrap{ArgContent: value.runtimeName}, argument.pos)
	}
	return instruction, false, nil
}

type operand struct {
	argType vm.ArgT
	surface bool
	content vm.ArgContWrap
}

func (c *compiler) parseOperand(input token, expected vm.ArgT) (operand, error) {
	if expected == vm.PUB_BYTES && input.quoted {
		return operand{
			argType: vm.PUB_BYTES,
			surface: true,
			content: vm.ArgContWrap{ArgContentBytesIfSurface: []byte(input.text)},
		}, nil
	}
	if expected == vm.PUB_I64 && !input.quoted {
		if value, err := strconv.ParseInt(input.text, 10, 64); err == nil {
			return operand{
				argType: vm.PUB_I64,
				surface: true,
				content: vm.ArgContWrap{ArgContentInt64IfSurface: value},
			}, nil
		}
		if looksLikeInteger(input.text) {
			return operand{}, compileError(input, "invalid int64 value %q", input.text)
		}
	}

	if input.quoted {
		return operand{}, compileError(input, "literal has the wrong type")
	}
	if err := requireIdentifier(input); err != nil {
		return operand{}, err
	}
	value, ok := c.variables[input.text]
	if !ok {
		return operand{}, compileError(input, "variable %q is not allocated", input.text)
	}
	if value.argType != expected {
		return operand{}, compileError(input, "expected %s, got %s", typeName(expected), typeName(value.argType))
	}
	return operand{
		argType: value.argType,
		content: vm.ArgContWrap{ArgContent: value.runtimeName},
	}, nil
}

func looksLikeInteger(value string) bool {
	if value == "" {
		return false
	}
	start := 0
	if value[0] == '+' || value[0] == '-' {
		start = 1
	}
	return start < len(value) && value[start] >= '0' && value[start] <= '9'
}

func appendOperand(code *vm.Code, argType vm.ArgT, surface bool, content vm.ArgContWrap, pos vm.TokPos) {
	code.ArgType = append(code.ArgType, vm.ArgTypeWrap{Type: argType, TokenPos: pos})
	code.IsArgSurface = append(code.IsArgSurface, vm.IsSurfaceWrap{IsSurface: surface, TokenPos: pos})
	content.TokenPos = pos
	code.ArgContent = append(code.ArgContent, content)
}

func requireArity(tokens []token, minimum, maximum int) error {
	if len(tokens) < minimum || (maximum >= 0 && len(tokens) > maximum) {
		if maximum == minimum {
			return compileError(tokens[0], "%s expects %d operand(s), got %d", tokens[0].text, minimum-1, len(tokens)-1)
		}
		if maximum >= 0 {
			return compileError(
				tokens[0],
				"%s expects between %d and %d operands, got %d",
				tokens[0].text,
				minimum-1,
				maximum-1,
				len(tokens)-1,
			)
		}
		return compileError(tokens[0], "%s expects at least %d operand(s), got %d", tokens[0].text, minimum-1, len(tokens)-1)
	}
	return nil
}

func requireIdentifier(input token) error {
	if input.quoted || input.text == "" {
		return compileError(input, "expected a variable name")
	}
	for index, r := range input.text {
		if index == 0 {
			if r != '_' && !unicode.IsLetter(r) {
				return compileError(input, "invalid variable name %q", input.text)
			}
			continue
		}
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return compileError(input, "invalid variable name %q", input.text)
		}
	}
	return nil
}

func parseInteger(input token) (int64, error) {
	if input.quoted || !looksLikeInteger(input.text) {
		return 0, compileError(input, "expected an integer")
	}
	value, err := strconv.ParseInt(input.text, 10, 64)
	if err != nil {
		return 0, compileError(input, "invalid int64 value %q", input.text)
	}
	return value, nil
}

func typeName(argType vm.ArgT) string {
	switch argType {
	case vm.PUB_I64:
		return "pub_i64"
	case vm.PUB_BYTES:
		return "pub_bytes"
	case vm.PRIV_I64:
		return "priv_i64"
	case vm.PRIV_BYTES:
		return "priv_bytes"
	case vm.ISO_I64:
		return "iso_i64"
	case vm.ISO_BYTES:
		return "iso_bytes"
	default:
		return fmt.Sprintf("type_%d", argType)
	}
}

func validateControlFlow(code []vm.Code) error {
	type block struct {
		label vm.ArgContWrap
		pos   vm.TokPos
	}
	type labelDefinition struct {
		instructionAt int
	}
	type labelReference struct {
		label         int64
		pos           vm.TokPos
		instructionAt int
	}
	var stack []block
	labels := make(map[int64]labelDefinition)
	var references []labelReference

	for instructionAt, instruction := range code {
		op := instruction.OpCode.Code
		switch op {
		case vm.OP_BEGIN:
			label := instruction.ArgContent[0]
			value := label.ArgContentInt64IfSurface
			if instructionAt == 0 {
				return compileError(token{pos: instruction.OpCode.TokenPos}, "begin cannot be the first instruction")
			}
			if len(stack) > 0 {
				return compileError(token{pos: label.TokenPos}, "nested blocks are not supported")
			}
			if _, exists := labels[value]; exists {
				return compileError(token{pos: label.TokenPos}, "block label %d is already defined", value)
			}
			labels[value] = labelDefinition{instructionAt: instructionAt}
			stack = append(stack, block{label: label, pos: label.TokenPos})
		case vm.OP_END:
			label := instruction.ArgContent[0]
			if len(stack) == 0 {
				return compileError(token{pos: label.TokenPos}, "end label %d has no matching begin", label.ArgContentInt64IfSurface)
			}
			open := stack[len(stack)-1]
			if open.label.ArgContentInt64IfSurface != label.ArgContentInt64IfSurface {
				return compileError(
					token{pos: label.TokenPos},
					"end label %d does not match open block label %d",
					label.ArgContentInt64IfSurface,
					open.label.ArgContentInt64IfSurface,
				)
			}
			stack = stack[:len(stack)-1]
		case vm.OP_JMP:
			label := instruction.ArgContent[0]
			references = append(references, labelReference{
				label: label.ArgContentInt64IfSurface, pos: label.TokenPos, instructionAt: instructionAt,
			})
		case vm.OP_IF:
			label := instruction.ArgContent[1]
			references = append(references, labelReference{
				label: label.ArgContentInt64IfSurface, pos: label.TokenPos, instructionAt: instructionAt,
			})
		}
	}

	if len(stack) > 0 {
		open := stack[len(stack)-1]
		return compileError(token{pos: open.pos}, "begin label %d has no matching end", open.label.ArgContentInt64IfSurface)
	}
	for _, reference := range references {
		definition, exists := labels[reference.label]
		if !exists {
			return compileError(token{pos: reference.pos}, "block label %d is not defined", reference.label)
		}
		if definition.instructionAt > reference.instructionAt {
			return compileError(token{pos: reference.pos}, "block label %d has not been registered yet", reference.label)
		}
	}
	return nil
}

func tokenize(line string, lineNumber int64) ([]token, error) {
	var tokens []token
	for index := 0; index < len(line); {
		// This avoids splitting Chinese characters into multiple bytes for processing.
		r, size := utf8.DecodeRuneInString(line[index:])
		if unicode.IsSpace(r) {
			index += size
			continue
		}

		// comments are only allowed at the beginning of a line, and they consume the entire line.
		if r == '#' && index == 0 {
			break
		}

		start := index
		if r == '"' {
			// String literals may contain escaped quotes and are consumed as one token.
			index += size
			escaped := false
			closed := false
			for index < len(line) {
				current := line[index]
				index++
				if escaped {
					escaped = false
					continue
				}
				if current == '\\' {
					escaped = true
					continue
				}
				if current == '"' {
					closed = true
					break
				}
			}
			if !closed {
				return nil, &CompileError{
					Position: vm.TokPos{Line: lineNumber, Col: int64(utf8.RuneCountInString(line[:start]) + 1)},
					Message:  "unterminated string literal",
				}
			}
			value, err := strconv.Unquote(line[start:index])
			if err != nil {
				return nil, &CompileError{
					Position: vm.TokPos{Line: lineNumber, Col: int64(utf8.RuneCountInString(line[:start]) + 1)},
					Message:  fmt.Sprintf("invalid string literal: %v", err),
				}
			}
			tokens = append(tokens, token{
				text:   value,
				quoted: true,
				pos:    vm.TokPos{Line: lineNumber, Col: int64(utf8.RuneCountInString(line[:start]) + 1)},
			})
			continue
		}

		for index < len(line) {
			current, currentSize := utf8.DecodeRuneInString(line[index:])
			if unicode.IsSpace(current) || current == '#' {
				break
			}
			index += currentSize
		}
		tokens = append(tokens, token{
			text: line[start:index],
			pos:  vm.TokPos{Line: lineNumber, Col: int64(utf8.RuneCountInString(line[:start]) + 1)},
		})
	}
	return tokens, nil
}
