# processrunner

Go 进程执行包，提供同步执行、异步状态查询、取消与超时、后代进程清理、受限输出捕获和可选磁盘日志。

模块：`github.com/winezer0/processkit/processrunner`；要求 Go **1.25.5 或更新版本**。依赖标准库和 `golang.org/x/sys`，不依赖业务框架。

当前源码的未发版 macOS 修复会在发出 SIGKILL 后有界查询受管组成员，确认无存活成员再报告清理成功。僵尸成员的 EPERM 只有在状态查询成功且组内无存活成员时才被消除；真实权限错误、状态查询失败及退出未确认均保留。此修复不增加父进程异常退出自动回收或跨独立进程组的包含保证，其他 Unix 平台保持原有契约。

## 安装

```sh
go get github.com/winezer0/processkit/processrunner@latest
```

需要使用旧版 `Runner` 接口时固定到 `github.com/winezer0/processkit/processrunner@v0.0.3`；新接口不提供旧签名适配层。

本地联调可在消费项目的 `go.mod` 中添加（路径按实际位置调整）：

```go
replace github.com/winezer0/processkit => ../processkit
```

## 快速开始

下面的完整示例需要系统已安装 `git`：

```go
package main

import (
    "context"
    "fmt"
    "log"
    "time"

    "github.com/winezer0/processkit/processrunner"
)

func main() {
    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()

    result, err := processrunner.Run(ctx, processrunner.Invocation{
        Name:                  "git-version",
        Binary:                "git",
        Args:                  []string{"--version"},
        CaptureBytes:          64 << 10,
        RequireCompleteOutput: true,
    }, processrunner.RunOptions{})
    if err != nil {
        log.Fatalf("state=%s exit=%d: %v", result.State, result.ExitCode, err)
    }
    fmt.Print(string(result.Output))
}
```

`Run` 等待进程退出、后代清理、输出排空和日志关闭。参数直接传给可执行文件，不经过 shell；重定向、管道和通配符不会自动展开。需要 shell 行为时，由调用方显式选择 shell 并处理输入安全。

### 执行配置

Unix 下，`Start` 和 `Run` 会在启动前为目标普通文件添加所有者执行权限（`u+x`），保留其他权限位；修改失败则返回错误。支持显式路径（相对于 `Directory`）和 `PATH` 查找。常规可执行文件查找失败时，选择 `PATH` 中首个普通文件，但拒绝隐式的相对 `PATH` 匹配。Windows 权限不变。`CheckTools` 不修复权限，缺少执行权限时报告不可用。

| `Invocation` 字段 | 行为 |
| --- | --- |
| `Name` | 记录到快照和日志元数据的名称，可为空 |
| `Binary` | 必填的可执行文件名或路径；名称按 `os/exec` 规则查找 |
| `Args` | 参数数组，不包含可执行文件名 |
| `Directory` | 命令工作目录；空值继承当前目录，相对路径相对执行方当前目录解析 |
| `Environment` | 环境变量 map；map 中的值覆盖继承环境中的同名变量 |
| `CaptureBytes` | 合并内存捕获上限；非正数使用 `DefaultCaptureBytes`（1 MiB） |
| `LogBytes` | 每个磁盘输出流的上限；非正数使用 `DefaultLogBytes`（8 MiB） |
| `RequireCompleteOutput` | 内存捕获不完整时附加 `ErrOutputLimit`；仅磁盘截断不会触发该错误 |
| `Stdout` / `Stderr` | 可选原始输出 `io.Writer`，独立于捕获和磁盘上限 |

`Run` 和 `Start` 都接收 `RunOptions`。进程输出及配置的结果文件活动始终被观察，并记录最近活动时间；`StopOnIdle` 默认关闭，不会因为静默自动结束进程。

| `RunOptions` 字段 | 行为 |
| --- | --- |
| `ResultFiles` | 调用方提供的结果文件路径；相对路径以 `Invocation.Directory` 为基准（为空时以当前目录为基准）；文件创建、大小或修改时间变化会刷新最近活动时间 |
| `IdleTimeout` | 空闲停止阈值；仅在 `StopOnIdle` 开启时使用，必须为正数 |
| `StopOnIdle` | 显式开启后，进程日志和所有结果文件持续无变化达到 `IdleTimeout` 时停止进程；默认 `false` |
| `IdleSources` | 参与空闲判定的信号：`ActivityProcessStdout`、`ActivityProcessStderr`、`ActivityResultFiles`；空值沿用 stdout、stderr 和已配置结果文件的默认集合 |
| `IdleCondition` | `IdleAllSources`（默认）要求所有选定来源都空闲；`IdleAnySource` 在任一来源空闲后停止 |
| `StartupGrace` | 启动保护时间；保护期内不触发空闲停止，空闲计时最早从保护期结束开始 |
| `ProgressDetector` | `StopOnIdle` 开启时可配置逐行判定器；stdout/stderr 只有被判定为有效进度的完整行才刷新对应空闲计时，原始输出仍会照常捕获和记录 |

stdout/stderr 活动由进程管道直接记录，无需传入日志路径。结果文件活动每 250 毫秒轮询；启用空闲停止时，轮询间隔会缩短以匹配较短阈值。

检测器收到 stdout/stderr 原始输出行，按换行符或回车符分行，并在 stdout/stderr 间串行调用。建议解析递增的扫描数、请求数或待处理数，忽略时间戳、心跳和重复计数。超过 64 KiB 的单行会被忽略，避免异常输出造成无界缓冲。未配置检测器时，保持现有行为：任何原始 stdout/stderr 输出都会刷新空闲计时。

```go
lastScanned := 0
options := processrunner.RunOptions{
    StopOnIdle: true,
    IdleTimeout: 30 * time.Second,
    IdleSources: []processrunner.ActivitySource{
        processrunner.ActivityProcessStdout,
        processrunner.ActivityResultFiles,
    },
    ProgressDetector: func(source processrunner.ActivitySource, line string) bool {
        if source != processrunner.ActivityProcessStdout {
            return false
        }
        scanned, ok := parseScannedCount(line) // 调用方按扫描器日志格式实现
        if !ok || scanned <= lastScanned {
            return false
        }
        lastScanned = scanned
        return true
    },
}
```

`Start` 会复制参数切片和环境变量 map。`Binary`、`Args`、`Directory` 和 `Environment` 按原样传入执行层；变量展开由调用方在调用前完成。包不调用 shell。包没有标准输入配置；命令标准输入连接空设备，不用于交互式终端会话。

`processrunner` 不解析配置路径或展开变量。需要变量时，由调用方提前解析 `Binary`、`Directory`、参数和环境值；`Directory` 应使用调用方已确认的路径。

配置路径需要变量展开和候选目录查找时，调用顺序为 `expand` → `pathresolver` → `processrunner`。环境值和参数中的变量由调用方用 `expand.Expand` 提前处理。

`Directory` 的相对路径相对于调用方进程的当前工作目录解析；`WithLogDirectory` 的相对日志目录也依赖该工作目录。工作目录变化可能改变它们指向的位置；需要稳定位置时请传入绝对路径。

## 异步执行与状态

以下片段假设已有 `ctx` 和 `invocation`，并位于返回 `error` 的函数中：

```go
handle, err := processrunner.Start(ctx, invocation, processrunner.RunOptions{})
if err != nil {
    return err
}
defer handle.Stop()

snapshot := handle.Snapshot()
_ = snapshot
// 需要取消时调用 handle.Stop()。
result, err := handle.Wait(context.Background())
_ = result
return err
```

- `Start(ctx, invocation, options)` 在进程启动并完成平台进程树绑定后返回；启动失败不返回 Handle，`Run` 此时返回空 `Result` 和错误。
- `Start` 的 context 控制执行生命周期；`Wait(ctx)` 的 context 仅控制本次等待。等待超时返回空 `Result` 和 context 错误，进程可能仍在运行。
- `Stop` 可重复调用。调用后仍需 `Wait` 或等待 `Done`，确认清理完成。执行 deadline 不保证函数在该时刻立即返回，收尾仍需时间。
- `Snapshot`、`Stop`、`Wait`、`Done` 可并发使用；结果和快照均为独立副本。完成后的 `Wait` 可重复调用，并优先于已取消的等待 context 返回最终结果。
- `Done` 在后代清理、输出排空和日志关闭完成后关闭。默认 `ProcessRunner{}` 可并发复用，不保留已完成任务；`Runner` 和 `AsyncRunner` 可用于依赖注入。

快照包含 `Name`、实际命令 `PID`、`State`、`StopReason`、`ExitCode`、UTC 起止时间、最近输出时间、最近活动时间、`OutputBytes` 和 `Truncated`；`Result` 另含合并输出 `Output`。

状态包括 `starting`、`running`、`success`、`failed`、`canceled`、`timed_out`。`StopReason` 区分 `exited`、`idle`、`deadline` 和 `canceled`。空闲停止是预期结束，状态为 `success` 且不单独返回错误；阶段 deadline 以 `timed_out` 状态和 `deadline` 原因返回，不单独作为执行错误。主动取消仍返回 context 错误。终态优先级为超时、取消、其他失败、成功。输出超限或清理错误不会覆盖取消/超时语义。即使命令退出码为 0，输出写入、清理或最终日志关闭/保存失败也可能使整体执行失败；应同时检查错误、状态、停止原因和退出码。

阶段执行 deadline（`Start` 的 context 到期）记录为 `timed_out` 状态和 `deadline` 原因，不单独作为执行错误；等待 deadline（`Wait(ctx)` 到期）则返回空结果和 `context.DeadlineExceeded`，且不会停止进程。启动前 context 已取消或到期时，`Start` 直接返回 context 错误。错误可合并多个原因：用 `errors.Is` 检查 `context.Canceled`、`context.DeadlineExceeded`、`ErrOutputLimit`、`io.ErrShortWrite` 或 `exec.ErrWaitDelay`；用 `errors.As` 检查正常执行路径的 `*exec.ExitError`。取消路径以 context 错误为主，不保证同时返回退出错误。未正常退出时，`ExitCode` 可能为 `-1`。

## 输出与日志

stdout/stderr 分别读取，再合并到有界捕获；两路之间不保证严格的时间顺序。`OutputBytes` 统计脱敏后、内存截断前的输出字节数。`Truncated` 表示内存捕获或任一磁盘流发生截断；上限到达后仍继续读取输出。

### 原始输出 Writer

`Stdout` / `Stderr` 在脱敏前接收未经上限截断的原始字节。调用方负责 Writer 的存储、权限和敏感信息处理；库不会关闭它们，也不会将它们序列化到 Linux guardian 载荷。两个流共用 Writer 时，Writer 必须支持并发写入。

Writer 错误或短写会触发进程终止，并使执行失败；短写转换为 `io.ErrShortWrite`。Writer 的 `Write` 必须能够及时返回，关闭管道无法中断永久阻塞的用户回调。

Writer 必须保持可用，直到 `Done` 关闭、`Run` 返回，或 `Wait` 返回最终结果。仅因等待 context 取消而返回的 `Wait` 不代表执行完成，此时不能关闭 Writer。

进程退出与输出排空独立进行：先清理受控后代，再等待两路输出完成。因此正常主进程退出后，后代持有管道不会仅因清理顺序而产生 `ErrWaitDelay`。清理后的输出排空时限目前为 2 秒；到期关闭管道并附加 `exec.ErrWaitDelay`，输出可能不完整。该时限不能中断阻塞中的 Writer。

### 磁盘日志

```go
ctx = processrunner.WithLogDirectory(ctx, "./private-process-logs")
result, err := processrunner.Run(ctx, invocation, processrunner.RunOptions{})
entries, readErr := processrunner.ReadLogs("./private-process-logs", 16<<10)
```

未设置日志目录时仅做内存捕获。启用后，每次执行创建 `process-*` 目录，包含 `stdout.log`、`stderr.log` 和 `process.json`。元数据不记录参数或环境变量；输出文件仍可能含敏感信息。文件创建使用目录 `0700`、文件 `0600`，已有目录权限不会自动收紧；Windows 访问控制还取决于目录 ACL。

显式 `Environment` 项的变量名包含 `TOKEN`、`PASSWORD` 或 `SECRET`（不区分大小写）时，其非空值会在库内捕获和磁盘输出中脱敏，支持跨写入边界匹配。不扫描继承环境中的凭证，也不处理原始 Writer；该机制不能代替调用方的敏感信息管理。

`ReadLogs(directory, tailBytes)` 返回含 `ID`、快照、`Stdout`、`Stderr` 的 `LogEntry` 切片：

- `tailBytes` 必须为 1–65536，每个流最多返回相应数量的尾部字节；按字节截取可能切开 UTF-8 字符。
- 目录不存在时返回空列表。读取通过根目录约束，拒绝越出日志根目录的符号链接；损坏或不可读条目会导致调用返回错误。
- 当前只枚举前 64 个目录项，再过滤 `process-*` 并按名称排序；其他项也占枚举额度。不保证最新记录、时间顺序或完整列表，没有分页/游标。
- 调用方负责日志目录可信性、保留期限和清理。运行中元数据可能滞后，读取不是事务快照；最终保存失败或宿主异常退出后，磁盘状态可能与内存终态不一致。

## 工具健康检查

```go
health := processrunner.CheckTools(ctx, []processrunner.Tool{
    {Name: "git", Binary: "git", VersionArgs: []string{"--version"}},
})
```

返回顺序与输入一致，每项 `ToolHealth` 包含 `Name`、`Ready`、`Version`、`Error`。先查找可执行文件，再通过同一执行器运行版本命令；每项执行 context 最多 3 秒，并受调用方 context 限制，收尾可能延长实际耗时。成功时合并捕获最多 4096 字节，并清理 ANSI 控制符和换行。`Tool.VersionRegex` 可选；设置后取输出中的首个完整匹配，无匹配时版本为空。未设置时先按 `version`、`release` 等标签提取常见版本格式，包括 `1.2`、`v1.2.3`、`1.2.3.4` 及常见预发布/构建后缀；找不到时保留清理后的原始输出。最终版本最多保留 20 个 Unicode 字符。

`VersionArgs` 中的每项都是独立 argv 参数，直接传给 `os/exec`，不会经 shell 拼接或拆分；例如 `[]string{"--version", "--short"}` 会作为两个参数执行。

每个工具独立启动 goroutine，目前没有并发上限；大列表应由调用方分批或限流。检查适用于只读版本命令，`Ready` 不代表完整业务能力验证。

## 平台保证与边界

| 平台 | 取消及正常退出后的后代清理 | 宿主意外退出 |
| --- | --- | --- |
| Windows 10 / Server 2016 及以上 | 原生 CreateProcess 使用 JOB_LIST 创建属性，在子进程执行前加入独占 Job；终止后等待 Job 活动进程数归零 | 最后一个 Job 句柄关闭时触发 kill-on-close |
| Linux | guardian 管理独立进程组；取消先 SIGTERM，宽限期后 SIGKILL；正常退出后清理组内后代 | 所有权管道断开后 guardian 清理进程组 |
| macOS / 其他 Unix | 独立进程组，取消或正常退出后以 SIGKILL 清理组内后代 | 无宿主异常退出后的自动清理保证 |

Linux guardian 重新运行宿主可执行文件；包初始化识别首个参数 `--processrunner-internal-guardian` 并分派内部入口，随后调用 `os.Exit`。该参数和 `PROCESSRUNNER_INTERNAL_INVOCATION` 环境变量保留给内部使用。重新执行也会运行 guardian 入口之前的依赖初始化，需要考虑初始化副作用；无需单独部署 guardian。调用载荷通过 JSON/base64 环境变量传递，大参数/环境会额外占用系统启动空间；内部载荷在传给实际命令前移除。

进程组无法约束主动 `setsid` / `setpgid` 脱离的后代；宿主退出保证也依赖 guardian 或 Job 机制正常工作。本包不提供恶意程序沙箱、跨平台 CPU/内存配额、暂停恢复、自动重启、持久化调度或服务重启后的任务恢复。其他 Unix 使用通用实现，但未纳入当前原生 CI；不声明支持 Windows/Unix 以外的平台。

## v0.2.1 接口与清理契约

启动配置统一放入 `Invocation`，管道状态仍由内部 `invocationConfig` 管理。现有 `Run`、`Start` 和 `StartStdio` 签名不变，`Runner`、`AsyncRunner` 没有新增必需方法。`Invocation` 增加字段，旧的按位置初始化不再兼容，应使用带字段名的初始化。

资源限制通过 `Invocation.Limits` 配置，Windows 隐藏窗口通过 `Invocation.HideWindow` 配置。v0.1.10 的两个平行启动入口及独立启动配置类型已删除，调用方应迁移到 `Start` 或 `StartStdio`。`RunOptions` 继续独立表达活动检测与空闲终止策略，不重复存入 `Invocation`。`ResourceLimits` 在 Windows Job 创建子进程前配置整棵树的 CPU 百分比和提交内存上限；其他平台请求硬限制时返回 `ErrResourceLimitsUnsupported`。`Handle.ResourceUsage` 保留 Job 峰值提交内存；`UserTime`、`SystemTime` 仅表示 Windows 根进程的最终 CPU 时间，其他平台返回零值，避免将 Linux guardian 的时间误报为业务进程时间。

```go
handle, err := processrunner.Start(ctx, processrunner.Invocation{
    Binary: binary,
    Args: arguments,
    HideWindow: true,
    Limits: processrunner.ResourceLimits{CPUPercent: 25, MemoryCommitBytes: 512 << 20},
}, processrunner.RunOptions{})
```

上例硬限制仅适用于 Windows；所有权和有界清理语义仍由同一个 Handle 提供。空闲期限和启动宽限期使用单调时钟，UTC 时间仅用于快照及日志，系统时钟调整不会改变空闲预算。

强制停止后的退出确认及启动失败回滚等待均有界。未确认退出时返回 `ErrExitUnconfirmed`，后台等待者继续回收退出状态，`CleanupError` 不会报告成功。`Done` 表示清理尝试结束，必须结合清理错误判断结果。用户提供的 Writer/Detector 仍须遵守非阻塞约定。

`Run` 原有的超时结果契约保持不变：通过 `StopReason`/`State` 判断 deadline。需要保持 `os/exec` 错误语义的适配层应合并 context 错误与清理错误。

## 测试与 CI

交互式协议使用 `StartStdio(ctx, invocation)`：返回的 `Stdio.Stdin`、`Stdio.Stdout` 是原始文件管道，由同一个 `Handle` 管理。协议 stdout 不进入有限输出捕获、日志脱敏或 Writer 回调；stderr 仍使用普通输出处理。调用方读写协议后，应调用 `Stop` 并等待 `Wait`/`Done`；正常退出也会清理后代和管道。`CleanupError` 在完成后区分取消请求与实际清理失败。`Wait` 的 context 超时仅停止等待，不能据此认为进程已退出。

交互式回归从 `PROCESSKIT_LIFECYCLE_FIXTURE` 指定的 Vulndemo Go 源码构建 fixture；本地默认明确引用相邻 `../../mgcodesec/vulndemo/others/process-lifecycle/main.go`。CI 会检出独立 Vulndemo 仓库并设置该路径；Vulndemo 新 fixture 发布前，远程 CI 尚不能验证此集成。

[常规 CI](../.github/workflows/ci.yml) 在 push、pull request 和手动触发时运行 Windows/Linux 测试与 Linux race。[发布生命周期验证](../.github/workflows/lifecycle-release.yml) 手动指定发布标签，执行 Windows/Linux/macOS 原生生命周期、race、vet，并以独立 module 下载发布版本运行共享消费 fixture。每项发布验证的结果应以对应提交和 Actions 日志为准。

| 原生目标 | Runner | 普通测试 / vet | race |
| --- | --- | --- | --- |
| Windows | `windows-latest` | 是 | 是 |
| Linux | `ubuntu-latest` | 是 | 是 |
| macOS | `macos-latest` | 是 | 是 |

发布工作流当前只验证上述 runner 实际提供的架构，不据此声明其他架构已完成验证。

本地验证：

```sh
go test -count=1 -timeout=5m -cover ./...
go test -race -count=1 -timeout=5m ./...
go vet ./...
```

race 命令需在工具链支持的目标及具备相应 CGO 编译环境时运行。测试覆盖同步/异步执行、并发等待和停止、状态副本、输出截断/脱敏、大量双路输出、Writer 错误/短写、取消/超时状态优先级、最终元数据失败、日志访问边界、后代持有输出管道，以及 Windows/Linux 宿主强制退出后的清理。

## 许可证

[Apache License 2.0](../LICENSE)。
