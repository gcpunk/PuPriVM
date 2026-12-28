#![no_main]

sp1_zkvm::entrypoint!(main);

pub fn main() {
    let integers: Vec<i64> = sp1_zkvm::io::read();
    let byte_values: Vec<Vec<u8>> = sp1_zkvm::io::read();

    assert_eq!(integers.len(), 1, "expected exactly one int64 input");
    assert_eq!(byte_values.len(), 1, "expected exactly one byte input");

    let payload_len =
        i64::try_from(byte_values[0].len()).expect("payload length does not fit in int64");
    let result = integers[0]
        .checked_add(payload_len)
        .expect("sum does not fit in int64");

    let mut public_values = Vec::with_capacity(18);
    public_values.push(0x02);
    public_values.extend_from_slice(&13u32.to_le_bytes());
    public_values.push(0x00);
    public_values.extend_from_slice(&8u32.to_le_bytes());
    public_values.extend_from_slice(&result.to_le_bytes());
    sp1_zkvm::io::commit_slice(&public_values);
    sp1_zkvm::io::commit_slice(&[0x02, 0, 0, 0, 0]);
    sp1_zkvm::io::commit_slice(&[0x02, 0, 0, 0, 0]);
}
