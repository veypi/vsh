# vsh 未来开发计划

状态：2026-10-27。

本文只记录虚拟 shell 自身的未完成工作，不描述具体嵌入产品或外部进程沙箱实现。已完成事实见根目录 `CHANGELOG.md`，现行契约见 `docs/reference/spec.md`。

## 跨平台验证

- 在 linux / windows 真实环境运行命令解析器、嵌套执行、注入文件系统拒绝无副作用（`fs.ErrPermission` → 126 + stderr 诊断）和预算回归；当前开发机结果不能替代这些平台的行为验证。

## 性能基准

- `bench/` P0 + P1 与执行栈对照已落地（116 个用例、JSON/Markdown、原始样本与 compare），覆盖 output/network/server、Runtime/Session 并发、完整 host-backed FS 矩阵，以及 4 条只读流水线的 Bash/vsh × 物理/虚拟/混合对照。剩余可选项为 [benchmarks.md](benchmarks.md) 的 P2 contrib 用例；正式基线仅在发版时由维护者生成。
