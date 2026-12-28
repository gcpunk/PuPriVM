# SP1 function called from VM assembly

This project passes one public `int64` and one public byte string to an SP1
function. The function returns their sum (the integer plus the byte-string
length) in its first public-values commit. The VM also emits its input values
as its own public output.

## Build and run

The full workflow needs Go 1.26, Rust/Cargo with `cargo proof`, and the
`serializesp1in`, `exerssp1only`, and `vrfrssp1only` tools:

```sh
go run ./cmd compile \
  --vm-source ./examples/sp1-call/main.vm \
  --functions-dir ./examples/sp1-call/functions \
  -w ./sp1-call-build
```

Provide the integer and bytes as separate VM input arrays. The bytes use
standard JSON base64 encoding:

```json
{
  "public": {"int64": [7], "bytes": ["aGVsbG8="]},
  "private": {"int64": [], "bytes": []}
}
```

Then execute and verify:

```sh
go run ./cmd execute \
  --program ./sp1-call-build \
  --in ./examples/sp1-call/input.json \
  -w ./sp1-call-run
go run ./cmd verify --program ./sp1-call-build --ewkdir ./sp1-call-run
```

For the example input above, the SP1 result is `12`. The VM call arguments are
ordered by `axe_meta.json`: the `int64` and byte-string inputs correspond to
indices 0 and 1 in the signature. The input serializer writes the int64 vector
followed by the byte-vector, which is why the guest reads `Vec<i64>` and then
`Vec<Vec<u8>>`.

The guest uses `commit_slice` for the public-values format parsed by this
repository: a typed list containing the result, followed by empty encrypted
output and hash-commitment lists. The first list's int64 value is little-endian.

## Without Cargo

If Cargo/SP1 is unavailable, the VM source and its function metadata can still
be validated with the repository's Go test suite:

```sh
go test ./core/project
```

That test compiles the example VM assembly and checks that its call signature
matches the function metadata. It does not claim to build the Rust guest or
produce an SP1 proof.
