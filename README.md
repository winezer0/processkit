# processkit

`processkit` 是面向 Go 应用的工具库，包含引擎配置校验、路径解析、变量展开和受控的外部进程执行。需要 Go 1.25.5 或更高版本。

## 包

| 包 | 用途 |
| --- | --- |
| [`engineconfig`](engineconfig/README.md) | 规范化并校验引擎配置、平台二进制和路径条目。 |
| [`proxy`](proxy/README.md) | 代理模式、协议、URL 校验及子进程环境映射。 |
| [`enginepaths`](enginepaths/README.md) | 展开并解析引擎路径，检查路径并构造子进程环境。 |
| [`expand`](expand/README.md) | 展开内置变量、调用方变量以及可选的环境变量和主目录。 |
| [`pathresolver`](pathresolver/README.md) | 按候选目录顺序解析路径并检查目标类型。 |
| [`processrunner`](processrunner/README.md) | 启动外部程序、捕获输出并管理进程生命周期。 |

## 安装

```sh
go get github.com/winezer0/processkit
```

## 快速示例

```go
ctx := context.Background()
result, err := processrunner.Run(ctx, processrunner.Invocation{
	Name: "tool-version",
	Binary: "/path/to/tool",
	Args: []string{"--version"},
	CaptureBytes: 64 << 10,
}, processrunner.RunOptions{})
if err != nil {
	return err
}
fmt.Print(string(result.Output))
```

导入 `processrunner` 的程序需在示例前导入 `context`、`fmt` 和 `github.com/winezer0/processkit/processrunner`。命令以参数数组直接执行，不经 shell。更多选项见各包文档。

## 开发

```sh
go test ./...
```
