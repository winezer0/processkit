# pathresolver

`pathresolver` 将文件或目录路径解析为绝对路径，并按指定类型检查文件系统状态。相对路径可依次在工作目录、宿主程序目录和调用方提供的额外目录中查找。

## 用法

```go
result, err := pathresolver.Resolve("config/app.yaml", pathresolver.Options{
	Kind:             pathresolver.KindFile,
	WorkingDirectory: "/srv/app",
	ExecutablePath:   "/srv/app/bin/service",
	AdditionalBases: []pathresolver.Candidate{
		{Path: "/etc/service", Source: pathresolver.SourceFallback},
	},
})
if err != nil {
	return err
}
fmt.Println(result.Path, result.Exists, result.Source)
```

`KindAny` 接受任意已存在的文件系统项，`KindFile` 要求普通文件，`KindDirectory` 要求目录。候选目录按工作目录、可执行文件目录、额外目录的顺序尝试。绝对路径直接检查，不会回退到其他候选目录。

`Result` 包含绝对路径、采用的基目录和来源。若没有候选项存在但路径可解析，结果会标记 `Exists: false`；无法解析或目标类型不符时，返回包含候选失败信息的 `ResolveError`。

## 候选顺序与结果

相对路径候选顺序为：

1. `Options.WorkingDirectory`；空值时使用进程当前目录。
2. `Options.ExecutablePath` 所在目录；空值时使用 `os.Executable()`。可执行文件符号链接会尽可能解析。
3. `Options.AdditionalBases` 中的目录，保持调用方给定顺序；来源未指定时记为 `SourceFallback`。

候选基目录必须存在且是目录。找到符合 `Kind` 的目标即停止搜索。若目标缺失但能安全选定候选路径，返回第一个缺失候选并设 `Exists` 为 false；不会创建该路径。若某候选路径存在但类型不符，会继续搜索后续候选；若没有匹配项，则 `ResolveError.Failures` 记录失败原因。权限等非“路径不存在”错误也会保留在失败信息中。

绝对路径不会应用工作目录或回退候选。它被清理后直接检查；目标不存在时返回 `Exists: false`，目标类型冲突或其他文件系统错误时返回 `ResolveError`。传入空路径或无效 `Kind` 会立即返回普通错误。

`ResolveError` 包含原始输入和每个失败候选的来源、路径及原因，可用 `errors.As` 取得结构化信息。`Source` 可能是 `absolute`、`working-directory`、`executable-directory` 或 `fallback`。

导入路径：`github.com/winezer0/processkit/pathresolver`。
