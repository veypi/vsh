# vsh 能力性能基准（bench 模块）设计

状态：2026-12-17，P0 + P1（§9 步骤 1–6）与执行栈对照已实现：116 个用例（policy 组 6 例已随 vsh 去授权化删除）、报告与 compare 均已落地，覆盖纯 CPU、output/interactive/server、network、Runtime/Session 并发、完整 host-backed FS 矩阵，以及 4 条流水线 × 4 种执行栈；P2 contrib 与正式基线尚未实施。
本文描述目标设计与当前边界，不改变任何现行契约；现行契约见 [../reference/spec.md](../reference/spec.md)，
未完成工作清单见 [todo.md](todo.md)。

## 1. 目标与非目标

目标：

- 用**公开嵌入 API** 评估 vsh 各项能力的性能，给开发期回归提供统一入口与可比数字。
- 一份能力清单（维度 → 用例 → 固定 workload → 正确性断言），任何能力变更都能在同一条基线上前后对比。
- 统一报告：JSON（机器可比，保留原始样本）+ Markdown 表格（人读），带环境与 workload 指纹。
- 基线**每个版本入库一次**：发版时由维护者在固定参考环境、干净 release commit 上重跑；日常改动不更新基线、不 bump 版本号。

非目标（本期明确不做）：

- 不做 CI 回归闸门，不做阈值阻断；对比结果只提示。
- 不做可嵌入的评分 API（`bench.Run` 返回能力分）——那是 aic 侧联合基准的事，见 §8。
- 不替代各包现有的 `*_bench_test.go` 私有实现微基准，它们保留原位，继续服务包内白盒回归。
- 不重复维护公开 API 的同规格用例：根模块 [benchmarks_test.go](../benchmarks_test.go) 及其专用 helper 由本 suite 取代；
  [fs/benchmarks_test.go](../fs/benchmarks_test.go) 中与 §4 同规格的公开 API 用例也迁入 bench/ 并删除原副本。
  其余不同 workload 的包内用例保留；同名、同 fixture、同指标的两份实现不得并存。
- 不向根模块引入任何新依赖，不新增根模块的公开包或接口，因此不触发 SPEC 同步。
- 不发布、不打 tag：`bench/` 与 `examples/` 同级，属于不发布目录。

## 2. 形态与边界

独立 Go module，不进库本体：

- 路径 `bench/`，`module github.com/veypi/vsh/bench`，`go 1.26.0`。
- `require github.com/veypi/vsh` + `replace github.com/veypi/vsh => ../`（in-tree 开发用；`replace` 不会到达消费者，与 contrib 模块同一纪律）。
- 依赖只有 stdlib 与根模块；统计对比若需要 benchstat，通过 `go run golang.org/x/perf/cmd/benchstat@<pin>` **外部调用**，不写进 `bench/go.mod`。
- 在更大的 Go workspace 里跑时用 `GOWORK=off`（与 contrib 模块一致）。

只用公开 API：

- 运行时：`vsh.New` 与 `With*` 选项、`Runtime.NewSession` / `Runtime.Run`、`Session.Exec` / `Interact` / `FileSystem` / `Limits`。
- 文件系统：`vsh.InMemoryFileSystem` / `SeededInMemoryFileSystem` / `HostDirectoryFileSystem` / `MountableFileSystem` / `ReadWriteDirectoryFileSystem` / `CustomFileSystem`，以及 `fs` 包构造器 `NewMemory` / `NewTrie` / `NewHost` / `NewOverlay` / `NewMountable` / `NewReadWrite` / `NewSnapshot`。
- 解析与展开（parse / expand 组直接调用）：`shell/syntax` 的 `NewParser().Parse` 与 `NewPrinter().Print`；`shell/expand` 的 `Config` / `Fields` / `Environ` / `Arithm`（两者是 spec §5.2/§7 列出的受支持公开包）。
- 限额：`vsh.Limits`（= `limits.Limits`），经 `WithLimits` / `WithConfig` 注入。
- 其他：`server.Serve` / `ListenAndServeUnix`、`vsh.NewCurl(client)` 显式注册的 `network.Client`，以及 `network.New` 创建的内置客户端。

这条约束是刻意的：bench 测的是**嵌入者实际走的那条路径**，同时也是一次公开 API 的体检；包内私有路径（解释器、展开、FS 内部）由现有包内微基准负责。

## 3. 目录布局

```
bench/
  go.mod  go.sum  README.md  .gitignore   (.gitignore 含 reports/)
  suite.go          Case 类型、能力清单校验与稳定排序
  cases.go          当前能力清单与公开 API 叶子用例
  fixtures.go       确定性 fixture 生成器（固定规模、固定顺序、无随机输入）
  guards.go         skip/failure 记录与计时内轻量结果护栏
  runner.go         串行执行、preflight、逐用例 benchtime 与状态采集
  report.go         JSON + Markdown 报告与环境指纹
  compare.go        与 baseline.json 或另一份报告对比（只提示）
  bench_test.go     把 suite 扇出成 go test -bench 的子基准
  *_test.go         runner、报告、compare、fixture 的单元回归
  cmd/vsh-bench/    runner：跑全量/子集、写报告、compare 子命令
  baseline.json     每版本入库一次的参考环境基线
  reports/          本地产物（不入库）
```

`Case` 字段约定：

| 字段 | 含义 |
| --- | --- |
| `Group` | 能力维度（§4 的组名），报告按它分组 |
| `Name` | 用例名，只含 `[A-Za-z0-9_]` 与 `/`；`Group/Name` 是稳定且唯一的 case ID，报告与比较按固定顺序排列 |
| `WorkloadVersion` | 用例定义版本；fixture、操作边界、backend、limits 或语义预期变化时递增，旧基线不与新版本直接比较 |
| `Workload` | 可规范序列化的 workload 参数：规模、形状、backend、limits、threads、并发度、缓存冷热与 setup 边界 |
| `Noise` | `stable`（纯 CPU）/ `noisy`（含磁盘、IPC、网络传输）；这是提示分类，实际离散度仍由样本判断 |
| `Family` / `Variant` | 可选的同任务执行栈对照身份；stack 组分别为流水线名与执行栈名 |
| `Requires` | 前置能力常量枚举：`tempdir` / `symlink` / `unixsocket` / `hostdir` / `loopback` / `bash` / `physical_commands`；缺失即 skip 并在报告里写明原因 |
| `Backends` | 可选，限定用例适用的 fs 后端集合（空 = 全部）；某后端无该语义时 skip 并记录原因 |
| `Benchtime` | 可选，慢用例固定迭代数的默认 benchtime（如 `20x`）；runner 串行逐用例应用，`go test -bench` 下用 `-benchtime` 手工对齐 |
| `Fn` | `func(b *testing.B)`，**叶子函数：内部不得再调用 `b.Run`**；完整校验在计时外，计时循环内只做轻量结果护栏 |

## 4. 能力维度与用例

规模都是固定值（写在 `fixtures.go` 并进入 `Workload`），保证不同版本执行同一任务。**固定规模不代表不同机器的绝对数字或 Δ 可直接比较；回归对比只在同一参考环境下进行，见 §7。**

| 维度 | 用例 | 指标 |
| --- | --- | --- |
| parse | 经 `shell/syntax` 公开 API：1k / 10k 行脚本 `Parse`；深嵌套（循环 + 函数 + here-doc + 命令替换）；`Print` 回写 | ns/op、B/op、allocs/op |
| expand | 经 `shell/expand` 公开 API：glob 宽目录（1k 项）/ 深目录（32 层）/ 无匹配；参数展开（`Fields`）；environ 遍历；算术（`Arithm`） | ns/op、B/op、allocs/op |
| session | `NewSession` 会话创建（不是进程冷启动）；`Runtime.Run` 与 `Session.Exec` 暖路径；空脚本（`true`）每请求开销；子 shell 快照；管道往返（virtual pipe 小包）；管道大吞吐（64 MiB 穿过 `cat \| wc -c`）；固定并发度的 `Runtime.Run` / 多 Session Exec | ns/op、B/op、allocs/op、payload throughput |
| fs | 后端矩阵 {memory, trie, host-backed, overlay(host+memory), mountable, readwrite} × {stat 深路径, open+read 小文件, readdir 宽/深, realpath 符号链, 并行 stat, rename 子树, remove 子树}；clone 与 seeded init 仅 memory/trie | ns/op、B/op、allocs/op、payload throughput |
| command | `find` 树遍历（1k 文件）；`grep -r`（200 文件 × 250 行）；`rg --files` 与 `rg -l`（`--threads 1` / `8` 两档）；`sort \| uniq`（20k 行）；`tar -czf` + `tar -xzf` 往返（200 × 20 KiB） | ns/op、B/op、allocs/op、payload throughput |
| output | stdout 捕获（1 MiB）；ANSI 剥离；interactive exec（`Exec{Interactive:true}` 与 `Session.Interact` 往返）；`server` 模式单次 exec 往返（unix socket） | ns/op、B/op、allocs/op、payload throughput |
| network | `curl` 经注入的 `network.Client`：内存桩（小响应、大响应流式 Sink、固定响应）；`network.New` + loopback server 的 allow 小/大响应与流式路径；allowlist 被拒路径（不发生传输，单独标 `stable`） | ns/op、B/op、allocs/op、payload throughput |
| stack | 4 条只读流水线（`find\|wc`、递归 `grep\|wc`、`sort\|uniq\|wc`、`cat\|wc`）× Bash+物理 / vsh+物理 / vsh+虚拟 / vsh+混合；统一脚本与确定性物理目录 fixture，混合栈仅 `wc` 用虚拟命令 | ns/op、B/op、allocs/op、payload throughput、同次 vs Bash 延迟比 |

用例约束备注：

- `fs` 矩阵里 `Clone()` 在公开 API 上只存在于 `*fs.MemoryFS` 与 `*fs.TrieFS`；`init` 特指 `SeededMemory(files).New(ctx)` / `SeededTrie(files).New(ctx)`。其他后端由 `Backends` 限定 skip，不伪称有同一 seeded 语义。
- 超出默认 limits 的用例用 `WithLimits` 显式覆盖并写进 `Workload`：64 MiB 管道吞吐要放宽 `MaxFileBytes`（默认 8 MiB）；1 MiB stdout 捕获正好等于默认 `MaxStdoutBytes`，须放开到更大值并断言 `StdoutTruncated == false`。默认 limits 见 `api.go` 的 `New`。
- 需要真实目录的用例（host-backed / overlay / readwrite / unix socket）在 `Requires` 声明，Windows 等平台按能力 skip；preflight 同时探测临时目录与具体后端构造，不把环境限制当失败。host-backed 是只读后端，rename/remove 只覆盖 overlay 与 readwrite；loopback 网络也用能力探测。
- 并发与多线程用例必须把并发度、线程数和 `GOMAXPROCS` 写入报告；不同并发配置不直接比较。

contrib 命令（awk / jq / sqlite3 / yq / htmltomarkdown）是独立 module，bench 默认不依赖；作为后续可选项，用 build tag `contrib` 隔离，默认不跑（见 §9 P2）。

## 5. 运行方式

```sh
cd bench
GOWORK=off go vet ./...
GOWORK=off go test -bench . -run '^$' -benchmem -count 5          # 全量
GOWORK=off go test -bench 'fs/' -run '^$' -benchmem               # 单组
GOWORK=off go run ./cmd/vsh-bench -count 5 -out reports           # 写 JSON + Markdown
GOWORK=off go run ./cmd/vsh-bench -group fs -count 5 -out reports # 单组（runner）
GOWORK=off go run ./cmd/vsh-bench compare baseline.json reports/latest.json
```

- runner 用 `testing.Benchmark` **串行**逐个执行 `Case.Fn`，因此 `go test -bench` 与 runner 走同一份清单、同一份断言，不存在两套 workload。
- `Case.Fn` 必须保持叶子。即使某些 Go 版本的 `testing.Benchmark` 能为 `b.Run` 返回顺序执行子基准的估计值，也不使用这种聚合结果：逐用例归因、状态采集与报告都要求一个 case 对应一个叶子结果。
- `testing.BenchmarkResult` 只提供性能结果，不提供报告的 `status` / `skip_reason` / `validated` / 失败原因。runner 必须先做 `Requires` / `Backends` preflight，再用 case-local recorder 包装执行；Fn 内所有能力 skip 与断言失败统一经过 `guards.go` 记录原因，禁止绕过 helper 留下无状态结果。
- 逐用例 `Benchtime` 通过 testing 标志在下一次 `testing.Benchmark` 调用前设置并恢复；它属于进程全局测试配置，因此 runner 不并行执行 case。
- `-count` 默认 5；runner 支持 `-group` / `-case` 过滤。慢用例按 `Case.Benchtime` 固定迭代数（`go test -bench` 下用 `-benchtime=20x` 对齐），压低方差与总时长；全量 `-count 5` 是分钟级，按组跑更实用。
- 报告环境指纹：`go version`、GOOS/GOARCH、OS 版本（best-effort）、`runtime.NumCPU`、`runtime.GOMAXPROCS(0)`、CPU 型号（best-effort，读不到写 `unknown`）、相关 build 标志、Bash 与物理工具路径/版本（可用时）、根模块 `VERSION`、git rev 与 dirty 标记、本次跳过的用例及原因。

## 6. 正确性护栏与测量边界

- 每个用例分三层校验：
  1. **计时前完整校验**：完整检查 exit code、stderr、stdout 和文件系统结果；预期失败用例检查 `ExitCode != 0` 与指定错误子串。
  2. **计时内轻量护栏**：只检查 exit code、条目数、输出长度等 O(1) 或已随操作自然得到的字段，并把结果写入 sink，防止无效执行或结果被优化掉。禁止在计时循环内做完整大字符串/大文件比较。
  3. **计时后完整校验**：再次执行完整结果检查。任何一层失败都标 `status=failed`、`validated=false`，不参与 compare，runner 返回非零；只有完整校验通过才写 `validated=true`。

  预校验与 fixture setup 完成后必须 `b.ResetTimer()`；计时循环结束后先 `b.StopTimer()`，再做后校验，保证校验成本不进入样本。
- fixture 输入全部确定：固定规模、固定内容、固定顺序，无随机数、无测试生成的当前时间，断言里不出现宿主绝对路径。fixture 以有序文件列表经公开 FS API 逐个播种；不能只把 map 排序后交给 `SeededMemory` / `SeededTrie`，因为它们内部仍会按 map 随机顺序遍历。可观察的输入 ModTime 必须固定；运行时自身维护的时间元数据不属于可比较 fixture 输出。
- 每个用例在 `Workload` 中说明 setup 边界与缓存冷热。parser 是否复用、AST 是否预解析、session 是否复用、host 文件页缓存是否预热，都不得隐含在实现里。
- 写入类用例（rename / remove / tar）每轮在 `b.StopTimer()` 期间恢复相同初始状态并验证轻量前置条件，再 `b.StartTimer()` 执行被测操作。每轮临时产物本轮清理，不得在计时外反复 `b.TempDir()` 并累积到 benchmark 结束；稳态读类用例的 fixture 在计时外一次建好。
- 极短写操作用例若被每轮 StopTimer/StartTimer 与 reset 严重干扰，应改成固定 batch 并在 `Workload` 中说明 batch 口径，不拿失真的单 op 数字充数。

## 7. 报告与基线

- `bench/reports/<UTC 时间>-<goos>-<goarch>.json|md` 是本地产物，不入库（`bench/.gitignore` 含 `reports/`）。compare 也可比较任意两份本地报告，便于维护者建立自己的同机开发基线。
- `bench/baseline.json` 入库，**每个版本一次**：发版时由维护者在固定参考环境、干净 release commit 上重跑并替换；日常改动不动基线、不 bump 版本号。当前开发工作区允许 dirty，只提示；正式 baseline 不允许 dirty。
- JSON 形状在 `report.go` 顶部注释固化，含 `schema_version`、`environment`、`cases[]`。每个 case 含 `group`、`name`、`workload_version`、`workload`、`noise`、可选 `family` / `variant` / `requires`、`status`、`skip_reason`、`error`、`validated`、原始 `samples[]` 与派生统计。
- 每个 sample 保留 `n`、`ns_per_op`、`payload_bytes_per_op`、`alloc_bytes_per_op`、`allocs_per_op`、`bytes_per_second`。其中 payload 来自 `SetBytes`，alloc 来自内存统计，两者不得混用；未设置的指标省略，不用 0 冒充。`testing.BenchmarkResult.Extra` 中的自定义指标也按 unit 保留。
- 每个用例取 `-count` 次 `ns_per_op` 的中位数，离散度 `spread = (p75 - p25) / median`。原始样本必须入库，median/spread 只是派生值，不能成为唯一数据。
- stack 用例另带 `relative`：以同次报告内同 `family` 的 `bash_physical` 为参照，`latency_ratio = variant / Bash`，`speedup = Bash / variant`。只选一个非参照 case 或参照失败时记录不可比状态，不伪造数值；这与跨报告 compare 是两套独立口径。
- compare 先检查 `schema_version`、case ID、`workload_version` 与规范化 `Workload`；任一不同就不给 Δ，并分别标 `incompatible_schema` / `changed_workload`。
- 回归 Δ 还要求 `go version` / GOOS / GOARCH / OS 版本 / CPU 型号 / `runtime.NumCPU` / `GOMAXPROCS` 一致；任一不同只展示绝对值并标 `different_environment`。CPU 或 OS 信息任一侧缺失而无法确认一致时，同样不给 Δ。跨机器报告可以存档和观察，但不得把 Δ 解释为代码回归。
- 在环境与 workload 一致时，`stable` 组本次或基线任一侧 `spread > 20%` 标 `unstable` 不判定，否则中位数变慢超过 `+20%` 标 regression，变快只列数字；`noisy` 组只列数字。该阈值是**启发式提示，不是统计显著性结论，也不阻断 CI**。
- git rev 不同是版本对比的正常输入，不参与环境匹配；dirty 只按上述 baseline/current 规则处理。

## 8. 与 vbox / aic 的关系

- vbox + vsh 的**联合基准**（vsh 调度 + vbox 沙箱子进程的端到端开销）放在 aic 仓，不进 vsh / vbox：两仓文档只描述各自的通用库，不写对方的配置域。
- 本仓 bench 的虚拟栈只测 vsh 进程内能力，不启动 vbox，也不声称任何 OS 级隔离语义（vsh 不是 OS 沙箱，见 [../reference/threat-model.md](../reference/threat-model.md)）。stack 对照中的物理命令是 bench 私有、逐命令显式注册的 `os/exec` adapter，不进入根模块，也不增加宿主命令 fallthrough。

## 9. 实施步骤

P0（先做最小可比闭环，全部纯 CPU、跨平台可跑）：

1. **[已完成]** 建 `bench/` module、`suite.go` 注册表、`fixtures.go`、`guards.go`、`bench_test.go`；同时实现 runner、`report.go`、`compare.go`、原始样本、环境与 workload 匹配。
2. **[已完成]** 接入 10 个代表性用例，覆盖 parse / expand / session / memory+trie fs / command / policy，不先展开完整矩阵。
3. **[已完成]** 同一 commit 连跑两次并验证样本与 compare；单元回归覆盖强制失败、skip、失败样本隔离，以及不同 environment / workload 保留绝对值但不给 Δ。
4. **[已完成]** 已迁移根模块公开 API benchmark 及专用 helper，删除 `benchmarks_test.go` / `bench_helpers_test.go`；FS 同规格公开 API 用例已迁移并删除 16 个重复子用例，保留 lazy file、hard link、parallel open、真实 host traversal 与 200 文件 Bootstrap 等不同 workload。六组已扩展为 70 个纯 CPU 用例，含 memory/trie/mountable FS 矩阵；host-backed/overlay/readwrite 与并发项仍归 P1。

P1（含 IPC / 磁盘 / 网络传输与并发）：

5. **[已完成]** output 组已覆盖 stdout 捕获、ANSI、interactive exec、`Session.Interact` 与 Unix server RPC 往返；network 组已覆盖注入 client 的 Body/Sink 形态、loopback allow 小/大响应与流式路径，以及无传输 deny。Unix socket 使用短临时路径，避免完整 benchmark 名超过平台路径长度限制。
6. **[已完成]** 固定 GOMAXPROCS 并发的 Runtime.Run、独立 Session 与共享 Session 用例已落地；host-backed/overlay/readwrite 的读矩阵与 overlay/readwrite 写矩阵已落地，host fixture 每轮换树并清理，后端构造失败按能力 skip。

执行栈对照（已完成）：

7. **[已完成]** 新增 16 个 stack 用例；Bash 禁用 profile/rc，四种栈共用脚本和确定性物理目录内容，输出统一按数字语义校验。物理 adapter 只在 bench 内注册；报告记录 Bash/物理工具指纹与同次 vs Bash 比值。

P2（可选，未实施）：

8. **[待实施]** contrib 命令用例（build tag 隔离）。

发版时：由维护者在固定参考环境、干净 release commit 上跑全量并随发版替换一次 `baseline.json`；日常实现不更新基线，也不更新版本号。

验收：`GOWORK=off go vet ./...` 干净；全量跑通且每个用例都有计时前后完整校验与计时内轻量护栏；失败和跳过都有原因；原始样本完整；不同环境或 workload 不产生误导性 Δ；同一参考环境重复运行的 `stable` 组离散度可解释；公开 API 同规格用例没有双重维护。

## 10. 风险与已知边界

- host-backed / overlay / readwrite 用例依赖真实文件系统，标 `noisy`；跨机器只保留绝对值，不计算回归 Δ。
- server 组含 unix socket IPC，标 `noisy`；Windows 等平台按能力 skip。
- network 的 loopback allow 路径标 `noisy`；allowlist deny 在传输前完成，不得把它当作网络传输性能。全组不出外网、不读宿主代理环境变量、不依赖 DNS。
- 默认 limits（`MaxFileBytes` 8 MiB、`MaxStdoutBytes` 1 MiB）会把大吞吐/大输出用例判成失败，fixture 必须显式 `WithLimitOverrides` 并检查截断标记。
- `stable` / `noisy` 只是先验分类；纯 CPU 用例也会受频率、温度和系统负载影响，最终以重复样本的离散度提示为准。
- `NewSession` 只表示会话创建，不覆盖 CLI 进程冷启动；CLI 进程基准仍由 `cmd/vsh/benchmarks_test.go` 负责。
