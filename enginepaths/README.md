# enginepaths

`enginepaths` 展开并解析外部引擎路径、检查文件系统目标，并准备子进程环境。它不读取应用配置，也不下载或安装引擎。

## 解析与校验

```go
paths, err := enginepaths.ResolveEnginePaths(enginepaths.EnginePathsConfig{
	EngineName: "nuclei",
	BinaryPath: "${APP_DIR}/third/nuclei/nuclei",
	ConfigPath: "${APP_DIR}/configs/nuclei.yaml",
	WorkingDirectory: "${APP_DIR}",
})
if err != nil { return err }
if err := enginepaths.ValidatePaths(paths, "nuclei"); err != nil { return err }
```

`ResolveEnginePaths` 返回已展开的 `ResolvedPaths`，要求提供二进制路径。裸命令名按工作目录、宿主程序目录和系统 `PATH` 搜索；显式路径按指定位置解析。配置文件、CA、工作目录、插件目录、环境变量和依赖均可按需提供。依赖需从 `engineconfig.EngineConfig` 显式传入 `EnginePathsConfig.Dependencies`。

`ValidatePaths` 检查目标存在状态和类型。插件条目可设为必需或可选；缺失的可选目录会跳过。独立路径可用 `ResolveStandalonePath` 解析。

### 解析配置字段

`EnginePathsConfig` 接受 `EngineName`、必需的 `BinaryPath`，以及可选的 `ConfigPath`、`CAFile`、`PluginDirs`/兼容字段 `PluginsDir`、`Dependencies`、`WorkingDirectory` 和 `Environment`。返回值包含对应的绝对路径和复制后的环境 map。`PluginsDir` 是首个插件目录的兼容快捷字段；多个目录保存在 `PluginDirs` 中。

二进制裸命令名先按当前工作目录和宿主程序目录定位，再查系统 `PATH`。其他相对路径按当前工作目录、宿主程序目录顺序定位；额外候选位置可通过直接调用 `pathresolver.Resolve` 提供。绝对路径直接检查该位置。解析阶段不会创建缺失目标；`ResolveEnginePaths` 可返回待检查的绝对路径，`ValidatePaths` 再报告必需文件或目录缺失。必需二进制须是普通文件，配置和 CA 须是普通文件，工作目录和插件目录须是目录。依赖按普通文件验证；`exe` 裸命令在解析阶段先查找程序。

## 变量和子进程环境

路径支持 `${APP_DIR}`（宿主程序目录）、`${ENGINE_DIR}`（引擎二进制目录）、`expand` 包的内置变量，以及 `~/`、`~\\` 主目录前缀。相对路径由 [`pathresolver`](../pathresolver/README.md) 按候选目录解析。此包不读取任意系统环境变量；需要展开时，请先显式调用 [`expand`](../expand/README.md)。

```go
environment, err := enginepaths.ExpandProcessEnvironment(paths.BinaryPath, paths.Environment)
```

此函数返回新的环境变量 map，展开内置路径变量，不修改输入 map。

### 独立插件目录

`ResolvePluginsDir` 将单个已存在目录转换为绝对路径。`ResolvePluginsDirs(entries, legacyPath)` 兼容旧式单路径，按列表顺序返回目录；缺失的可选项跳过，缺失的必需项或非目录路径返回错误。

导入路径：`github.com/winezer0/processkit/enginepaths`。
