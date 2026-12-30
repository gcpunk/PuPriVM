use anyhow::Result;
use clap::Parser;
use sp1_sdk::{ProverClient, Prover, ProvingKey};
use std::path::PathBuf;
use std::fs;

#[derive(Parser)]
#[command(name = env!("CARGO_PKG_NAME"))]
struct Cli {
    /// RsFunc 编译产物目录
    #[arg(long, short, visible_alias = "cwkdir")]
    compile_dir: PathBuf,

    /// 运行输出目录
    #[arg(long, visible_alias = "ewkdir")]
    execution_dir: PathBuf,

    /// function name
    #[arg(long, short, visible_alias = "fnname")]
    function_name: String,
}

#[tokio::main]
async fn main() -> Result<()> {
    env_logger::init();
    let cli = Cli::parse();

    run_verify(&cli.compile_dir, &cli.execution_dir, &cli.function_name).await?;

    Ok(())
}

async fn run_verify(
    compile_dir: &PathBuf,
    execution_dir: &PathBuf,
    function_name: &str,
) -> Result<()> {
    let pf_path: PathBuf = execution_dir.join("execution_out").join("proof.bin");
    let pv_path: PathBuf = execution_dir.join("execution_out").join("pv.txt");

    let proof = sp1_sdk::SP1ProofWithPublicValues::load(pf_path)?;
    let expected_public_values = hex::decode(fs::read_to_string(pv_path)?.trim())?;
    if proof.public_values.as_slice() != expected_public_values.as_slice() {
        anyhow::bail!("public-values file does not match the values embedded in the proof");
    }
    let elf_bytes = fs::read(compile_dir.join("elf-compilation").join("riscv64im-succinct-zkvm-elf").join("release").join(function_name))?;

    let client = ProverClient::from_env().await;
    let pk = client.setup(elf_bytes.into()).await?;
    client.verify(&proof, pk.verifying_key(), None)?;

    let summary = serde_json::json!({
        "status": "success",
    });
    println!("{}", serde_json::to_string(&summary)?);

    Ok(())
}