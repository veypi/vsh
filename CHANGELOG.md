# Changelog

本仓版本从 0.1.0 开始记录（0.1.0 之前的代码基础与归属见 README「来源与署名」）。
版本号见 [VERSION](VERSION)，遵循 SemVer：破坏性变更进位 minor。

## 0.4.0 — 2026-12-17

- **vsh 去授权化（破坏性，2026-12-17）**：vsh 只做 Shell 执行器，不再包含任何文件/命令/网络授权。①删除 `policy` 包（`Policy` / `NewStatic` / `CheckPath` / `IsDenied` / `SymlinkMode`）；执行预算拆为独立 `limits` 包（`vsh.Limits` = `limits.Limits`）。②`Config` 删除 `Policy` / `LimitOverrides` / `Network` / `NetworkClient`，选项 `WithPolicy` / `WithLimitOverrides` / `WithHTTPAccess` / `WithNetwork` / `WithNetworkClient` 删除，限额改用 `WithLimits`。③curl 不再隐式注册：`vsh.NewCurl(client network.Client)` 由调用方显式注册进命令表，网络能力属于该命令实例；`Invocation.Fetch` / `InvocationOptions.Network` 删除。④`CommandFS` 只做 cwd 解析、FS 调用、trace 与错误传递，`StatQuiet` 删除；FS 错误经 `ExitError` 透传并带 stderr 诊断（拒绝与失败不静默，`fs.ErrPermission` → 126）。⑤命令调度不再有 `AllowExec`；shell 语言内建（`printf` / `echo` 等）不再过命令准入。⑥`trace.EventPolicyDenied` / `PolicyEvent` 删除；`commands.WalkPolicy` 只剩并发 `Gate`（`DeniedRoots` 删除）。⑦process substitution 改用执行期虚拟端点。调用方（aic / aic-pod）负责带规则 FS、命令 decorator 与 NetClient。回归：全仓 `go test -count=1 ./...`、`-race`（根 / `commands` / `internal/shell` / `internal/builtins`）、`go vet`、`gofmt`、Windows/Linux 交叉编译通过。

- **新增 `bench/` 独立能力基准 module（2026-12-17）**：实现公开 API 的完整 P0，含 parse / expand / session / memory+trie+mountable fs / command / policy 共 70 个叶子用例、确定性有序 fixture、公开 clone factory、计时前后完整校验与计时内轻量护栏。`vsh-bench` 输出带环境指纹和原始样本的 JSON + Markdown，支持 workload / schema / environment 匹配后的非阻断 compare；失败与 skip 留原因，失败样本不参与对比。根模块 `benchmarks_test.go` / `bench_helpers_test.go` 已删除，FS 的 16 个同规格重复子用例已迁入；lazy file、hard link、parallel open、真实 host traversal 与 200 文件 Bootstrap 等不同 workload 保留。P1 已补齐 output/ANSI/interactive/Unix server、注入与 loopback network、Runtime/Session 并发及 host-backed/overlay/readwrite 矩阵；新增 16 个 stack 用例，以同一脚本和确定性物理目录 fixture 对比 4 条只读流水线的 Bash+物理、vsh+物理、vsh+虚拟与 vsh+混合执行栈，总计 116 个用例（policy 组 6 例已随 vsh 去授权化删除）。物理命令仅通过 bench 私有 adapter 显式注册，混合栈仅 `wc` 使用虚拟命令；报告记录 Bash/物理工具指纹和同次 vs Bash 延迟比，历史 compare 口径不变。host fixture 每轮换树并清理，后端构造支持性纳入 preflight，Unix socket 使用短路径规避完整 benchmark 名长度限制。可选 contrib 与正式基线仍待实施。回归：`bench/` 单元测试、vet、race、116 用例标准入口与双跑 compare、Windows/Linux 交叉编译，根包和 FS 包测试及保留 benchmark 复验。

- **contrib/nodejs 测试修复（2026-12-17）**：去授权化后新增的注入内存 FS 用例没有建默认工作目录（`/home/agent`），`Session.Exec` 在 chdir 阶段就失败；现在先 `MkdirAll` 再执行。`TestNodeJSShebangViaEnvWorks`（脚本无执行位 → 126）在 v0.3.8 已同样失败，本次未改动；`contrib/jq` 的 `TestJQSupportsColorAndMonochromeOutput`（v0.3.8 起非交互输出默认剥离 ANSI）与 `TestJQSupportsStreamErrorsMode`（gojq 报错文案）在 v0.3.8 已失败，本次未改动。

## 0.3.8 — 2026-12-11

- **`rg --json` 结构化输出 + 扫描前嗅探 + 多仓 gitignore（2026-12-12）**：①`--json` 从「兼容桩报错」变为真实实现，输出原生 rg message 流的子集（begin/match/context/end，path/lines 为 `{"text":...}`，无命中文件零输出），不支持的模式（count/only-matching/-l/--files-without-match/-q）显式报错；新增扩展 message `{"type":"skip","data":{"path":...,"reason":"minified"|"too_large"}}` 供平台 fs 工具聚合 note。②候选文件改为「先嗅探、后全读」：头部 64KB 采样判二进制（原生 rg 同口径，不再要求全文无 NUL）、`--max-filesize`（新 flag，K/M/G 后缀）超限不读内容、`--skip-minified`（隐藏 flag，命名约定 + 换行密度判定，不做需全读的平均行长兜底）；采样前缀经 MultiReader 拼回流，不重复读。③走查中逐目录识别 `.git` 边界：多仓工作区根（本身不是仓、子目录各自是仓）下各仓的 .gitignore 现在生效，此前只在启动点找一次 root 导致依赖目录全扫。回归：`rg_json_test.go`、`rg_multirepo_test.go`。

- **`rg` 并发化与走查减支（2026-12-12）**：①不跟随符号链接时跳过逐目录 `Realpath`（os.Root 型宿主 FS 上此前占 rg 总 CPU 约 40%，不跟随链接不可能出现目录环，逻辑路径即可去重）；②子节点目录/链接判定改用 `ReadDir` 的 `DirEntry`，不再逐节点 `lstat`；③新增 `--threads` / `-j`（0 = 自动，默认 min(GOMAXPROCS, 8)，1 = 纯顺序）。并发形态为**单线程深度优先走查 + ReadDir 预取池 + 流水式并行扫描**：走查产出即扫描、按派发序号落盘，因此并行与顺序输出逐字节一致，且随时可提前终止（平台 fs 工具要求「达到 limit 不做全树走查」，全量收集再扫描会把有匹配的搜索也拖成全树走查）；走查最多领先扫描一个有界窗口（jobs 缓冲 + 扫描窗口 + 预取）。另新增 `--max-depth` / `-d`、`--ignore-dir`、`--max-dir-entries`（目录跳过在 `--json` 模式发 skip message，文本模式保持安静）。回归：`internal/builtins/rg_parallel_test.go`（`-j1` 与 `-j8` 的 stdout/stderr/退出码等价，目录名含 `a`/`a.txt`/`a-b` 等易错形态）、`-race` 通过。基准 `rg_bench_test.go`（`AIC_RG_BENCH_ROOT` 启用，`AIC_RG_BENCH_PARALLEL_ONLY=1` 跳过顺序段）。

- **移除 `rg` 文件索引能力（2026-12-11）**：删除 `commands.FileIndex` / `FileIndexQuery` / `WithFileIndex` 及索引派生的 ignore 缓存；`rg` 内容搜索与 `--files` 文件列举统一实时走查，直接读取当前文件系统。

- **非交互输出默认剥离 ANSI 转义序列**：`Session.Exec` / `Runtime.Run` 的 stdout、stderr（含调用方 passthrough）在进入捕获前经流式状态机去掉 CSI（颜色、光标控制）与 OSC（超链接）序列；跨 `Write` 分块保持状态，畸形 CSI 不吞后续文本，超长未终止的 OSC（> 4 KiB）按文本透传，结尾未闭合的序列丢弃。两字节 ESC 序列、裸 ESC 与管道中间数据原样保留（避免改坏二进制输出），`Session.Interact` 交互会话不受影响。新增 `Config.PreserveANSI` / `WithPreserveANSI(bool)` 保留原始字节。回归：`ansi_test.go`。

## 0.3.7 — 2026-12-10

- **递归走查响应取消**：`rg` / `grep -r` / `find` / `du` / `chmod -R` 等走查此前只在命令入口拿到 `ctx`，遍历与读取循环里从不查询——cancel / 超时 / 断连对大目录完全失效（2026-12-08 实测：整家目录 `rg` 在 `bg kill` 之后仍占满约 10 核，任务状态 `kill-unresponsive`）。现在共享文件访问助手（`readDir` / `lstatPath` / `statPath` / `openRead` 等）与各走查器的递归入口、条目循环都查询 `ctx`，取消后立即返回 `ctx.Err()`。回归：`internal/builtins/walk_policy_test.go`（走查开始后取消即停）。
- **走查策略注入点（`commands.WalkPolicy` + `WithWalkPolicy`）**：嵌入方可拒绝过宽的根（`DeniedRoots`，规范化后精确匹配，子目录不受影响）并限制并发走查（`Gate`，返回 `release`）。走查器在进入目录走查前申请，命令结束时释放。

## 0.3.6 — 2026-11-27

- **curl 的 `-d @file` / `--data-raw` 语义对齐真实 curl**：`--data`（`-d`）此前把 `@file` 当字面量发出去，
  而真实 curl 是从文件读内容（`-d @-` 读 stdin）；`--data-binary` 则原样保留换行。
  现在 `-d @file` / `-d @-` 读文件内容并去掉 CR/LF（与真实 curl 一致），`--data-binary @file` 原样保留；
  `--data-raw` 单独标记，不再与 `-d` 混为一谈（`--data-raw @file` 仍按字面量发）。
  新增 `TestCurlDataAtFileAndStdin`、`TestCurlDataAtMissingFileFails` 两例。

## 0.3.5 — 2026-11-10

- **命令结果元数据通道**：新增并发安全的 `commands.ResultAttrs` 与 `Invocation.SetResultAttr`；一次脚本执行中的命令共享 collector，结果经 `ExecutionResult.Attrs` 返回独立快照。该通道承载图片附件等不适合写入 stdout 的结构化元数据；无 collector 的手工 Invocation 明确拒绝写入。测试覆盖命令透传、执行间隔离、并发写入与快照独立性。

## 0.3.4 — 2026-11-07

### 可选常驻文件索引（`commands.FileIndex`）

- **可选常驻文件索引（`commands.FileIndex`）**：新增 `commands.FileIndex` 能力接口与
  `WithFileIndex` 选项；`Invocation` 经 `policyFileIndex` 包一层，按当前文件系统策略逐个
  校验候选路径（索引不授予访问权，也不替代真实匹配）。内置 `rg` 在模式可提取必选字面量
  （长度 ≥ 3）时向索引取候选子集，未提供索引或索引不适用时保持实时遍历；
  `RGIndexCacheKey` 暴露索引修订号，供派生缓存失效。测试：`commands`、`internal/builtins`。

### 解释器可取消与停滞自限（awk / sqlite3）

- **awk 解释器可取消**：解释器改走 `interp.ExecuteContext`，VM 每 1000 条指令检查一次
  `ctx`，bg kill / exec 超时 / 断连的取消信号能到达 VM。起因是 2026-10-31 生产事故：
  用户脚本 `while` 循环索引写错，对着 3.8MB 单行 XML 无限循环，bg kill 回报 killed
  但解释器 goroutine 仍占满一个核（累计 119 CPU 小时、持续 5 天）。
- **新增停滞检测**：输入无新字节且输出无新字节超过阈值（默认 120s，`VSH_AWK_MAX_STALL`
  以秒覆盖，0=关闭）即中止，报 `stalled … possible infinite loop`。进展信号 = 读入字节 +
  写出字节（含 `print > "file"` 与管道写入，管道经 counting writer 计入并及时 flush）。
- **sqlite3 长查询可中断**：连接接 `SetInterrupt(ctx)`，此前只能等长查询跑完。
- 回归：`contrib/awk/stall_test.go`（ctx 取消 0.3s 内中止、死循环 1s 内自限、正常脚本不受
  影响、阈值可关闭、管道输出不计停滞）、`contrib/sqlite3` 递归 CTE 取消用例。

### curl 保留平台相对 URL

- **以单个 `/` 开头的输入不再被改写成 `https://…`**：`/skills/...` 这类平台相对 URL 原样
  送到网络层，不会变成 `https:///skills/...`。测试：`internal/builtins`。

## 0.3.3 — 2026-10-27

### 破坏性接口调整

- **命令准入统一为 `Policy.AllowExec(ExecRequest)`**：取代 `AllowCommand` /
  `AllowBuiltin`；一次请求携带名称、解析路径、来源（registry / builtin / path 等）、
  argv 与工作目录。注册命令、解释器内建与包装内建调用走同一入口，准入判定移到
  分发前，`Internal` 内部调用不再绕过。`policy.Config.AllowedBuiltins` 删除，
  允许列表只剩 `AllowedCommands`（按名称或解析路径命中）。
- **可执行文件改由 `commands.FileCommandResolver` 构造普通命令**：
  `Config.NativeExec` / `WithNativeExec` 移除，新增 `Config.FileCommands` /
  `WithFileCommandResolver`。解析器只构造命令、不执行文件也不产生副作用，返回
  `(nil, nil)` 表示无实现；构造出的命令与其他命令同走 `AllowExec`，无 shebang 的
  二进制不再由 shell 直接原生执行。
- 默认静态策略的允许列表并入解释器内建命令（新增
  `commands.ShellBuiltinNames()`）；含 `/` 的命令名同样先查注册表，注册实现优先于
  文件解析。

### 修复

- **shellpattern 不再因坏表达式 panic**：`ExtendedPatternMatcher` 用
  `regexp.Compile` 取代 `MustCompile`，编译失败返回错误并保留递归匹配回落；
  非法 UTF-8 模式不再进入 regexp 路径（`Filenames` 模式也不例外）；
  `regexpNext` 的多字节判定修正为 `c >= utf8.RuneSelf`。

### 文档

- 统一文档架构：`SPEC.md` → `docs/reference/spec.md`、`THREAT_MODEL.md` →
  `docs/reference/threat-model.md`、`TODO.md` → `docs/development/todo.md`，
  新增 [docs/index.md](docs/index.md) 文档地图；README / README.en / AGENTS /
  SECURITY 与 `internal/shell/docs_prune_test.go` 的引用同步。

## 0.3.2 — 2026-10-24

### 修复

- **身份键（UID/EUID）导出到命令可见环境**：此前 UID/EUID 只是只读 shell 变量，
  不在「命令可见环境」（内建命令读的那份：`commands.NewInvocation` 的 Env ←
  `invokeResolvedCommand` 的 currentEnv）里，内建读不到就回落默认虚拟身份
  （1000）。在真实属主不是 1000 的设备上（如 macOS 桌面用户 uid=501），按 POSIX
  权限档判定的内建会因属主档落空而落 group 档，把属主可写的目录误判为不可写
  ——典型症状：0755 目录里内建 `mv` 报 `Permission denied`，而同一目录里原生
  `/bin/mv` 正常、`cp`/`rm` 也正常（不涉 rename 权限档）。现在 UID/EUID 同时是
  只读变量与导出值：内建拿到真实身份，脚本仍改不动（`export UID=…` 报 readonly）。

- **解释器把断管（EPIPE）兜底收成 141，不再当致命错误**：注册命令写 stdout 时
  下游已关闭（`| head` 提前退出、管道右端命令不存在），若命令把裸 error 返回上来
  （漏了 `commands.BrokenPipe` → `ExitError{141}` 的映射），此前
  `fromHandlerError` 一律当致命错误：整段脚本被打断，还把真正的失败原因
  （如右端命令不存在）盖住。现在按 shell 惯例以退出码 141（128+SIGPIPE）收尾该
  命令、脚本继续执行；命令作者自己映射的契约不变，这里只是兜底。

## 0.3.1 — 2026-10-18

### 新增

- **curl 兼容旗标**：`-V/--version`（版本号跟随 vsh，见 `internal/vshversion`）、
  `-N/--no-buffer`、`-D/--dump-header FILE`、`-k/--insecure`（新增
  `network.Request.Insecure`，内置 transport 与 aic-pod NetClient 均生效）、
  `--compressed`、`--retry NUM` / `--retry-delay SECS`；`--http1.1` / `--http2` /
  `--http3` / `-g` / `--progress-bar` 作为兼容旗标接受（不再报 unknown option）。

### 修复

- **curl 无 `-o`/`-O` 时 stdout 也走流式投递**：此前整个响应体先读进内存再一次性
  写出——SSE/长连接在连接结束前零字节（`| head` 这类管道也拿不到数据）。现在与
  `-o` 同一条流式路径（`req.Sink`），每块写后立即 flush（有 `Flush()` 的 writer），
  `-i` 头块与 `-v` 行按到达顺序输出。
- **`-f` 在流式路径下不输出错误正文**（与真实 curl 一致）；`--retry` 只重试尚未写出
  正文字节的传输错误与 408/429/500/502/503/504，被重试那次响应的正文与 `-i` 头块都丢弃。

### 变更（破坏性）

- **`curl -v` 的调试输出去 stderr**：此前混在 stdout 里，管道场景会污染正文。
- `network.Request` 新增 `Insecure` 字段（忽略它的自定义 `network.Client` 实现行为不变）。

## 0.3.0 — 2026-10-16

### 新增

- **`commands.Registry.Unregister`**：摘除已注册命令（缺席幂等；在途调用持有自己的
  Command 引用自然跑完，摘除只结束未来的查找）。aic-pod 的 vtools 服务登记表用它
  做服务下架。

### 变更（破坏性）

- **响应体大小上限改为调用方配置，默认不限制**：`network.Config.MaxResponseBytes` 不再有
  10 MiB 内置默认值——`<= 0` = 不限制，`> 0` = 该次响应上限。原先「不配置也有一条内置
  上限」让大文件下载必定失败在客户端侧。各类成方按场景显式设：云端下载设 64 MiB（容器
  资源与存储配额都要设线），设备端不设限（磁盘与沙箱 fs 规则兜底）。
- **网络流式投递**：`network.Request` 新增 `Sink`（响应体边收边写进该 writer）与
  `OnResponse`（响应头到达、正文写出前回调，供调用方先写自己的前缀）；`Response` 新增
  `Streamed` / `BytesWritten`。忽略 `Sink` 的自定义 `network.Client` 实现仍照常返回
  `Body`（调用方两条路都必须能收）。新增导出 `network.CopyResponseBody`（逐块搬运 +
  上限判定），各客户端实现共用同一语义。

### 修复

- **`curl -o`/`-O` 不再把整个响应体读进内存再整块写盘**：目标文件先建好，响应体流式
  落盘（32 KiB 逐块），内存占用与文件大小无关；下载失败（网络错/落盘错/`-f` 失败）删除
  半截文件，不让残缺体冒充完整结果。`-i` 与 `-o` 同用时头块先于正文写入文件（与真实
  curl 一致；此前头块被丢弃），`-w %{size_download}` 对流式投递报告已写字节数。

## 0.2.0 — 2026-10-07

### 变更（破坏性）

- **命令查找与注册**：外部裸名改为「先查 Registry、再查真实 PATH」，显式路径只访问
  真实文件；不再生成、识别、修复或清理命令 stub 文件。Registry 不再写文件 hash，
  也不产生虚假的 `/bin` 路径。
- **`commands` 包**：删除 `Unregister`——注册表由调用方持有，注册后不再支持反注册。
- **包结构**：`internal/runtime` 并入根包，删除镜像 Runtime/Session 层与两份
  Config/DTO。此前 `WithConfig` 未透传 `NativeExec` 会造成静默漂移，现在只有一条
  构造路径。
- **移除 `contrib/python`（`python` / `python3` 命令）**：vsh 全树不再依赖任何上游
  `github.com/ewhauser/*` 代码——此前唯一残留是 `contrib/python` → `ewhauser/gomonty`
  （绑定层背后是 MIT 的 `pydantic/monty` 解释器；内置原生库 6 个 target 约 250MB）。
  `extras` 的命令清单/测试同步收敛：`extras` 现在聚合
  awk / html-to-markdown / jq / sqlite3 / yq 五个命令。需要沙箱内 Python 时，按嵌入
  面接入官方运行时（或 CLI/MCP 服务），不在库内自带解释器。
- **移除 LLM 工具契约模块与对应示例**：删除 `contrib/bashtool`（面向 LLM 的 bash
  工具契约）与 `contrib/codingtools`（`read`/`edit`/`write` 工具契约），以及仅有的
  两个使用者 `examples/adk-bash-chat`、`examples/vsh-eval`。理由：vsh 的定位是进程内
  shell 引擎（+ 沙箱原语），不携带 agent 侧的工具/schema/prompt 契约；`codingtools`
  在仓内零引用，`bashtool` 只被这两个示例使用（并把 extras 及 5 个命令模块的依赖拖进
  使用者的构建图）。需要同类契约时由集成方在自侧实现。

### 新增

- 导出 `commands.BrokenPipe`：断管（EPIPE）判定收敛为单点，内建命令与自定义命令
  共用同一实现。
- **CI（`.github/workflows/ci.yml`）**：gofmt 必须为空、`go vet` + `go test ./...`、
  darwin/linux/windows × amd64/arm64 构建、`contrib/*` 与 `examples` 模块构建。
- 平台支持面写入 [README](README.md) 「平台支持」：darwin / linux / windows 为支持面；
  其余平台不承诺行为（当前普遍可编译，含 unsupported 桩）。

### 修复

- **重定向落盘错误不再静默**：虚拟文件系统在 Close 时落盘，此前 `Close()` 的错误被
  丢弃——配额拒绝或写回失败会被报成 exit 0（例如 `>>` 追加超限静默丢数据）。现在
  Close 失败终结语句并返回非零退出。
- **PATH 搜索**：修复 Registry 与真实 PATH 混排时的解析与回退顺序（含显式路径场景）。
- **`access` 内建**：root 身份按 POSIX 真实行为绕过权限位检查。
- **跨平台编译修复（此前只在 darwin/linux/windows 上编过）**：18 个 GOOS/GOARCH 目标
  现有 17 个可编译。修掉：`ulimit` 的 `Rlimit` 值类型（FreeBSD/DragonFly 是 int64）；
  `unix.Getpgrp()` 在 solaris/illumos 返回 `(int, error)`（根与 `host/` 各一对
  `*_solaris.go`）；`cmd/vsh-gnu` 的 `syscall.ETXTBSY`（改为 unix/非 unix 一对
  `errTextBusy`）；plan9 缺 `EFBIG`/`EXDEV`/`syscall.Stat_t`/`mkfifoAt`（errno 与桩
  补齐）；wasip1 缺 `unix.Timespec`/`syscall.Getrusage`（`Lchtimes` 抽成 `lchtimesAt`
  平台对，`times_*` 覆盖 wasip1）。**陷阱**：`*_js.go` 这类文件名后缀会隐含限定
  GOOS，build tag 里加 `wasip1` 不生效——已改为 `*_wasm.go`。plan9 作为明确不支持
  平台，在包边界给出自解释失败（缺 POSIX errno 族与 fork/pipe 语义）。
- **oracle 用例改为可跳过**：`VSH_CONFORMANCE_RIPGREP` / `VSH_CONFORMANCE_DIFF` 未设时
  grep/diff/rg 一致性用例从「失败」改为「跳过」（新增 `RequireNixRipgrepOrSkip` /
  `RequireNixDiffOrSkip`，设了但指错仍失败），提示文案去掉已剪枝的
  `./scripts/ensure-*.sh`——否则 CI 必红。

### 文档

- README 重写为独立库用法（嵌入 API、命令行、扩展点、contrib、examples、发布、已知边界）。
- 新增本变更记录（`docs/` 下的平台集成进度表已移除——那是集成方内部记录，不属库文档）。
- **文档全量清理**：examples 的 `make run-*`（上游 Makefile 已剪枝）改为可跑的
  `cd examples && go run ./<name> …`；`internal/conformance/README` 的 `make` 目标改为
  `VSH_RUN_CONFORMANCE=1 go test …`；AGENTS.md 同步 contrib 清单/独立发版/`GOWORK=off`
  并删去过时的 `mvdan/sh` 一条；SPEC.md 的包布局段改成本仓现状（去 `packages/`、
  `tests/`）；THREAT_MODEL 加状态行并去掉已剪枝面；SECURITY 加支持面声明；`.gitignore`
  清掉上游 `website/` 等条目；全仓 25 个未格式化文件统一 `gofmt`。
- **对外定位改为独立维护**：删除 `FORK.md`（改名/剪枝/同步策略等 fork 叙事），
  README 开头不再提出来源；来源与署名收拢到 README 末尾「来源与署名」节（含基线与
  “不再跟踪上游”的声明），各处引用同步（SPEC/THREAT_MODEL/AGENTS/SECURITY/CHANGELOG/
  contrib）——上游归属署名仍保留在 [NOTICE](NOTICE)（Apache-2.0 要求）。
- **README 拆语言**：`README.md` 保持中文（面向使用者、仓库主入口），英文版移入
  `README.en.md`；两份顶部互相引用、内容同步。`AGENTS.md` 保持 AI/贡献者向，并补文档
  语言约定、平台矩阵与发版约定。

### 发布

- **`contrib/*` 改为各自独立发版**（均自 `v0.1.0` 起，tag 形如 `contrib/jq/v0.1.0`）：
  只引入需要的那一个模块，其余工具的依赖不进构建图。每个模块新增 `CHANGELOG.md`，
  并把 `require github.com/veypi/vsh` 从占位 `v0.0.38`（仓外无法解析）改为真实版本
  `v0.2.0`；`extras` 对其它 contrib 的依赖同步指向 `v0.1.0`。
- 新增 [`scripts/release-tags.sh`](scripts/release-tags.sh)：根 tag / contrib 批量 tag /
  单模块 tag，默认 dry-run，只建本地 tag 不推送。
- README 新增 「发布」节：版本面、发布顺序与**跟版约定**（根模块升 minor → 所有 contrib
  在同一窗口内各发一版并把 require 指向新根版本）。
- `examples/go.mod` 的根与 contrib require 同步改为真实版本。

## 0.1.0 — 2026-09-29

- 首个版本：以 Apache-2.0 的开源代码库 gbash（基线 `88728c5`）为起点独立维护——
  module 与包名改为 `vsh`，剪掉不需要的 website / 打包 / CI 资产，保留 `contrib/`、
  `examples/` 与规格文档（SPEC.md、THREAT_MODEL.md、SECURITY.md、AGENTS.md）。
  来源与署名见 README「来源与署名」与 [NOTICE](NOTICE)。
