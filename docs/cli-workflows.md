# CLI workflows

The `puprivm` CLI supports both a VM project workflow and the original
single-function Rust/SP1 workflow. Relative paths are resolved from the
invoking directory. Each command writes one JSON result to standard output.

## VM project workflow

### Project inputs

Pass a VM assembly source file and the directory containing Rust/SP1 functions:

```sh
puprivm compile \
  --vm-source ./project/main.vm \
  --functions-dir ./project/src/functions \
  -w ./compile_workdir
```

Every direct child directory of `--functions-dir` must contain `axe_fn.json`
and `axe_meta.json`. `axe_fn.json` selects the Rust function name, SP1 target,
and proof mode:

```json
{
  "source_language": "rs",
  "target_vrf": "sp1only",
  "function_name": "my_func",
  "prove_type": "PLONK"
}
```

`axe_meta.json` declares the ordered VM call inputs:

```json
{
  "req_input": ["int64", "[]byte"]
}
```

The assembly uses `call_rs my_func__internal_0 ...`; the suffix identifies that
call's proof/execution directory. Input types `int64`/`i64` and `[]byte`/`bytes`
are supported. Compilation builds the VM source and **all** direct child
functions, including functions not called by the VM. It writes `program.json`
and SP1 build outputs under the compile directory.

### Execute and jointly verify

```sh
puprivm execute --program ./compile_workdir \
  --in ./input.json -w ./execute_workdir
puprivm verify --program ./compile_workdir --ewkdir ./execute_workdir
```

`--program` accepts either the compile directory or its `program.json` file.
The optional input JSON contains public/private VM inputs; byte arrays use
standard JSON base64 encoding:

```json
{
  "public": {"int64": [7], "bytes": ["aGVsbG8="]},
  "private": {"int64": [], "bytes": []}
}
```

Execution writes the VM execution trace to `<wkdir>/trace.json`. Verification
replays that trace and verifies the SP1 proof for each `call_rs` instruction
reached during the replay. Functions not called on that execution path are
compiled but have no proof to verify. A failed replay or SP1 verifier returns
an error. Persisted traces omit private-memory values while retaining the
metadata needed for replay. SP1 verification also checks that `pv.txt` matches
the public values embedded in the proof before accepting the proof.

### Single-function workflow

For standalone Rust/SP1 functions, `--fnpath` continues to name a directory
containing `axe_fn.json`:

```sh
puprivm compile --fnpath ./my_func -w ./compile_workdir
puprivm execute --cwkdir ./compile_workdir --fnpath ./my_func \
  -i ./input.bin -w ./execute_workdir
puprivm verify --cwkdir ./compile_workdir --ewkdir ./execute_workdir \
  --fnpath ./my_func
```

In this mode `verify` verifies only the standalone SP1 execution; joint VM
trace/SP1 verification requires `--program`.

The `cargo proof`, `serializesp1in`, `exerssp1only`, and `vrfrssp1only`
executables must be available in the environment.
