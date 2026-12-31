# processrunner

`Invocation.Environment` 默认覆盖并继承父进程环境。设置
`ReplaceEnvironment: true` 后，该 map 就是子进程的完整环境，省略普通变量与设置
为空值保持区别。Unix 上 nil／空 map 表示空环境；Windows 必须显式提供非空
`SYSTEMROOT`（名称大小写不敏感），缺失／空值或大小写重复键会在启动前报错，
避免 Go 自动从宿主补入该变量。Linux／macOS 守护进程遵循相同替换策略。
调用方须显式提供 PATH 等运行需要的变量，并使用绝对 `Binary` 避免启动前的
宿主 PATH 查找。`ValidateEnvironment(map, replace)` 可复用启动前的环境校验。
此选项不改变取消、输出和进程树清理契约，也不要求管理员／root 权限。
processkit 不自动装配环境；系统目录、工具和可写目录由调用方选择。

`processrunner` 以参数数组直接启动外部程序，不经 shell，并管理输出捕获、运行状态、取消和进程树清理。默认单次输出上限为 1 MiB，私有日志上限为 8 MiB。

## 同步执行

```go
result, err := processrunner.Run(ctx, processrunner.Invocation{
	Name:       "tool-version",
	Binary:     "/path/to/tool",
	Args:       []string{"--version"},
	Directory:  "/work",
	Environment: map[string]string{"MODE": "check"},
	CaptureBytes: 64 << 10,
}, processrunner.RunOptions{})
if err != nil {
	return err
}
fmt.Printf("%s: %s", result.State, result.Output)
```

`Invocation` 还支持受控的标准输出/错误写入器、日志上限、要求完整输出、资源限制及 Windows 隐藏控制台选项。`ErrOutputLimit` 表示捕获结果超过上限，调用方不应把截断内容当成完整响应。

`Invocation` 字段说明：`Name` 用于诊断；`Binary` 是程序路径；`Args` 是独立 argv；`Directory` 是工作目录；`Environment` 默认是与父进程环境合并的覆盖变量 map，`ReplaceEnvironment` 开启时改为完整环境；`CaptureBytes` 控制合并后的内存捕获上限（默认 1 MiB）；`LogBytes` 控制每条输出流的日志保留上限（默认 8 MiB）；非正值使用默认值。`RequireCompleteOutput` 在捕获内容被截断时返回 `ErrOutputLimit`。可传入 `Stdout`、`Stderr` 写入器旁路收到原始未脱敏数据；调用方需保证并发写入安全，并保持写入器可用直至 `Done` 关闭。

结果中的 `Snapshot` 含 PID、状态、停止原因、退出码、起止时间、输出/活动时间、输出字节数及截断标记。状态包括 `starting`、`running`、`success`、`failed`、`canceled` 和 `timed_out`；停止原因包括正常退出、空闲、截止时间和取消。

## 异步执行

`Start` 返回可观察的 `Handle`。使用 `Snapshot` 查询状态，`Done` 等待结束，`Wait` 获取最终结果，`Stop` 请求取消。`StartStdio` 提供交互式标准输入输出。`ProcessRunner` 可实现同步 `Runner` 和异步 `AsyncRunner` 接口。

`Wait(ctx)` 中的 context 只限制调用方等待，不会停止子进程；停止进程请调用 `Stop()` 或取消启动时的 context。`Stop()` 是取消请求，不代表清理已完成。等待 `Done()` 后检查 `CleanupError()`，确认受管进程退出和资源清理结果。`Wait` 可被多个调用方并发使用，返回独立的结果副本。句柄须由 `Start` 创建，不应自行构造。

## 空闲停止与结果文件

`RunOptions` 可监视 stdout、stderr 和结果文件活动，在指定空闲时间后停止进程。`IdleCondition` 支持所有来源都空闲时停止（`all_idle`）或任一来源空闲时停止（`any_idle`）；`StartupGrace` 提供启动宽限期，`ProgressDetector` 可排除心跳等无效输出。未指定活动来源时，监视两个输出流以及已配置的结果文件。

启用 `StopOnIdle` 时必须设置正数 `IdleTimeout`。可用 `IdleSources` 选择 stdout、stderr、结果文件，重复或未知来源会使启动失败；选择结果文件时需配置 `ResultFiles`。未提供来源列表时按已配置的来源监视。默认条件是所有来源均空闲才停止（`all_idle`）；`any_idle` 表示任一来源空闲即停止。`StartupGrace` 不能为负。`ProgressDetector` 串行接收完整输出行；配置后只有检测器认可的行重置输出空闲计时器，原始输出时间仍会记录。检测器可能在 `Start` 返回后继续运行，因此应保持轻量。

## 日志与健康检查

通过 `WithLogDirectory(ctx, directory)` 启用私有运行日志，并用 `ReadLogs(directory, tailBytes)` 读取日志条目。日志按运行分目录创建，目录权限为 0700，文件权限为 0600；每条输出流分别受 `LogBytes` 上限约束。日志和内存捕获会对与环境变量名中含 `TOKEN`、`PASSWORD` 或 `SECRET` 对应的值做脱敏；旁路写入器收到的是原始数据。`CheckTools` 可并行检查多个工具的版本和健康状态。

日志元数据不保留命令参数或环境变量值。`ReadLogs` 的 `tailBytes` 控制每个日志文件返回的尾部字节数。健康检查由调用方提供工具路径、版本参数和可选正则表达式；单个版本探测有 3 秒超时，不会替调用方安装工具。

进程树清理使用平台能力：Windows 使用 Job Object，Linux 和 macOS 使用受管进程组，其他 Unix 系统使用进程组信号。硬资源限制并非所有平台都支持；不支持的平台会在启动时返回错误。

`ResourceLimits` 可设置 CPU 百分比和内存提交量上限，当前由 Windows Job Object 强制执行；其他平台配置硬限制会通过 `ErrResourceLimitsUnsupported` 报错。`Handle.ResourceUsage()` 可读取运行中用量或完成后的最终用量；只有 Windows 提供内核记账，其它平台返回零值。Unix 清理依赖进程组信号，无法把进程组外部启动的进程纳入管理。

所有 `Invocation` 字段均应使用具名字段初始化。可用 `ResourceLimits` 设置受支持的硬限制；`HideWindow` 仅影响 Windows。

## 导入路径

```text
github.com/winezer0/processkit/processrunner
```

