# VM assembly compiler

The `core/compiler` package compiles a small, line-oriented assembly language
into `[]vm.Code`. Each non-empty line contains one instruction; `#` starts a
comment. Integer literals are decimal. Byte literals are Go-style quoted
strings and are converted to UTF-8 bytes.

```go
code, err := compiler.Compile(`
alloc total pub_i64
add 20 22 total
output total
`)
```

## Instructions

```text
input [NAME TYPE INDEX]
alloc NAME TYPE [SIZE]
update NAME VALUE
drop NAME
add|sub|mul|div|eq_int|large_int LEFT RIGHT RESULT
eq_bytes LEFT RIGHT RESULT
if CONDITION LABEL
jmp LABEL
begin LABEL
end LABEL
call_rs FUNCTION__internal_INDEX [ARG...]
output NAME [NAME...]
```

`TYPE` is `pub_i64`, `pub_bytes`, `priv_i64`, `priv_bytes`, `iso_i64`, or
`iso_bytes`. These map to signed 64-bit stack values or byte-slice heap values
in public (`Pub`), private (`Priv`), and isolated (`Iso`) memory. Heap types
(`*_bytes`) require a non-negative size representable by the platform; stack
types do not take a size.

The compiler checks variable declaration, value type, memory mode, and
instruction arity. `update` and `output` support public variables only.
Arithmetic, conditions, and comparisons currently read public values only;
`call_rs` accepts public or private values but not isolated values. Isolated
memory is reserved for VM-managed data and cannot be read or updated by DSL
instructions. Integer and byte comparisons require a public `pub_i64` result
variable. Operands must match the instruction's value type. Byte literals use
double quotes, for example `"hello world"`.

The compiler also rejects literal division by zero, non-boolean literal `if`
conditions, nested blocks, and malformed block-label structure or references
before runtime.

An `input` line without operands is a no-op marker. To declare a VM input for
use by later instructions, write `input NAME TYPE INDEX`, for example
`input amount pub_i64 0`. Supported input types are `pub_i64`, `pub_bytes`,
`priv_i64`, and `priv_bytes`; indexes are zero-based within each type.

Labels are signed decimal integers, matching the VM's numeric block labels.
`call_rs` arguments are existing variables. Project compilation checks called
function names and argument types against each function's metadata; the VM
checks the runtime values again. The compiler reports syntax and static type
errors as `*compiler.CompileError`, including one-based source line and column.

This is a bytecode front end, not a source-language compiler. It compiles
directly to the VM instruction representation; execution and replay are
provided by `core/vm`.
