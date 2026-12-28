# PuPriVM

PuPriVM 是一个自设计虚拟机，提供指令执行、执行轨迹记录与回放，以及
Rust/SP1 函数的编译、执行和验证桥接。

## 能力范围

- VM：公共、隐私和隔离内存，指令执行与多步轨迹回放。
- 汇编 DSL：将逐条 VM 指令编译为 `[]vm.Code`，并支持 CLI 项目编译。
- 联合工作流：编译 VM 与目录下所有 Rust/SP1 函数，执行时记录轨迹，
  验证时回放 VM 并验证被调用的 SP1 证明。
- 单函数工作流：Rust/SP1 函数独立编译、执行和验证。
- 输出：所有 CLI 命令以单个 JSON 对象向标准输出返回状态。

## 快速开始

需要 Go 1.26、Rust/Cargo，以及以下外部可执行文件：
`cargo proof` 插件、`serializesp1in`、`exerssp1only` 和 `vrfrssp1only`。

```bash
go build -o puprivm ./cmd
```

在函数目录的 `axe_fn.json` 中选择实现：

```json
{
  "source_language": "rs",
  "target_vrf": "sp1only",
  "function_name": "my_func",
  "prove_type": "PLONK"
}
```

```bash
./puprivm compile --vm-source ./project/main.vm --functions-dir ./project/src/functions -w ./compile_workdir
./puprivm execute --program ./compile_workdir --in ./input.json -w ./execute_workdir
./puprivm verify --program ./compile_workdir --ewkdir ./execute_workdir
```

单函数模式仍可单独使用：

```bash
./puprivm compile --fnpath ./my_func -w ./compile_workdir
./puprivm execute --cwkdir ./compile_workdir --fnpath ./my_func -i ./input.bin -w ./execute_workdir
./puprivm verify --cwkdir ./compile_workdir --ewkdir ./execute_workdir --fnpath ./my_func
```

完整参数和产物说明见 [CLI 工作流](docs/cli-workflows.md) 和
[VM 汇编文档](docs/vm-assembly.md)。公开值提交格式见
[公开值提交标准](examples/simple/src/functions/about_commit.md)。SP1 函数和
VM 调用的端到端示例见 [examples/sp1-call](examples/sp1-call/README.md)。

## 主要目录

| 路径 | 用途 |
| --- | --- |
| `cmd/` | Cobra 命令行入口与 JSON 输出 |
| `core/compile/` | Rust/SP1 函数编译 |
| `core/execute/` | Rust/SP1 执行 |
| `core/verify/` | Rust/SP1 验证 |
| `core/bridge/` | VM 与外部执行工具的适配层 |
| `core/vm/` | 指令、内存、环境和执行轨迹回放 |
| `core/compiler/` | VM 汇编 DSL 编译器 |
| `core/utils/` | SP1 输入序列化与公开值解析 |
| `examples/` | 配置和提交格式示例 |

## 测试

```bash
go test ./...
```
