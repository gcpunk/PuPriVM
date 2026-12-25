# CLI workflows and file layout

The CLI operates on function directories and, for the `*-sce` commands, on a
program directory. Relative paths supplied to commands are resolved against
the directory where `axe` is invoked. Multi-character option names such as
`--fnpath` and `--cwkdir` are long options; only the explicitly documented
one-character aliases are available: `-w`, `-i`, `-p`, and `-n`. The function,
compile-directory, execution-directory, and target options have long names only.

## Function directory

`--fnpath` (default `./my_func`) must name a directory containing
`axe_fn.json`:

```json
{
  "source_language": "rs",
  "target_vrf": "sp1only",
  "function_name": "my_func",
  "prove_type": "PLONK"
}
```

The function config selects the source language, verification target, function
name, and proof mode. In the current implementation only `rs` + `sp1only` is
supported by all three single-function commands.

## Commands

### `axe compile`

Example: `axe compile --fnpath ./my_func -w ./compile_workdir`

1. Read `<fnpath>/axe_fn.json`.
2. For `source_language: "rs"` and `target_vrf: "sp1only"`, run
   `cargo proof build` with the function directory as its working directory.
3. Set `CARGO_TARGET_DIR` to `--wkdir` (`-w`, default
   `./compile_workdir`). Cargo writes its build output there.

### `axe execute`

Example: `axe execute --cwkdir ./compile_workdir --fnpath ./my_func -i ./input.bin -w ./execute_workdir`

1. Read `<fnpath>/axe_fn.json`.
2. Run the external `exerssp1only` command with the compile directory
   (`--cwkdir`, default `./compile_workdir`), configured function name
   and proof mode, and execution directory (`--wkdir`, `-w`, default
   `./execute_workdir`).
3. Pass `--input <path>` only when `--in` (`-i`) is supplied.
4. On success, report these expected files under
   `<wkdir>/execution_out/`: `pv.txt`, `report.json`, `proof.bin`, and
   `vkey.txt`.

The `exerssp1only` executable must be available on `PATH`.

### `axe verify`

Example: `axe verify --cwkdir ./compile_workdir --ewkdir ./execute_workdir --fnpath ./my_func`

1. Read `<fnpath>/axe_fn.json`.
2. Run the external `vrfrssp1only` command with the compile directory
   (`--cwkdir`, default `./compile_workdir`), execution directory
   (`--ewkdir`, default `./execute_workdir`), and configured function
   name.
3. Report success only when the executable returns a successful JSON status.

The `vrfrssp1only` executable must be available on `PATH`.

### `axe compile-sce`

1. Use `--path` (`-p`, default `./my_program`) as the program root.
2. Enumerate direct child directories of
   `<program>/src/functions/`; each is expected to contain `axe_fn.json`.
3. Compile each function using the same Rust/SP1-only workflow as `axe compile`,
   with `--wkdir` (`-w`, default `./sce_compile_workdir`) as the Cargo target
   directory.

`axe_pkg.json` is project metadata; this workflow does not currently load it.
Program entries are located in `<program>/src/entries/`, but compiling those
entries is not implemented.

### `axe execute-sce` and `axe verify-sce`

These commands do not have an implemented workflow yet. The repository has no
SCE parser or command-level input format, and the corresponding execute/verify
package APIs are empty. They must return an explicit unsupported-operation
error rather than report success without doing work.

## Path and artifact map

| Purpose | Path |
| --- | --- |
| Function config | `<fnpath>/axe_fn.json` |
| Function source and Cargo project | `<fnpath>/` |
| Single-function compile output | `--wkdir` / `CARGO_TARGET_DIR` |
| Single-function execution output | `<wkdir>/execution_out/` |
| SCE project metadata | `<program>/axe_pkg.json` |
| SCE function directories | `<program>/src/functions/<function>/` |
| SCE entry files | `<program>/src/entries/` |
| Example project | `examples/simple/` |

The external Rust commands receive compile/execution paths as arguments; those
paths and generated artifact names are defined by the respective commands.
