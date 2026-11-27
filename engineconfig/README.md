# engineconfig

`engineconfig` 定义外部引擎共用的配置结构和校验规则。它只校验配置格式与字段值，不读取配置文件，也不检查文件系统中的路径；路径解析和文件存在性检查由 [`enginepaths`](../enginepaths/README.md) 负责。

## EngineConfig

`EngineConfig` 可通过 YAML 标签嵌入应用自己的引擎配置。字段如下：

| YAML 字段 | Go 字段 | 说明 |
| --- | --- | --- |
| `enabled` | `Enabled` | 可选启用状态；`nil` 时 `EnabledByDefault()` 返回 `true`。 |
| `check_timeout_seconds` | `CheckTimeoutSeconds` | 引擎检查超时秒数。`Normalize()` 将 `0` 设为 30；`Validate()` 接受 1–300。 |
| `binary_path` | `BinaryPaths` | 按 `GOOS_GOARCH` 键配置路径字符串或结构化二进制条目。 |
| `config_path` | `ConfigPath` | 引擎配置文件路径。 |
| `ca_file` | `CAFile` | CA 证书文件路径。 |
| `plugins_dir` | `PluginDirs` | 插件目录；兼容单个字符串路径，也可配置带可选 `name` 和 `required` 字段的列表。 |
| `dependencies` | `Dependencies` | 依赖路径；支持单个字符串或路径列表，条目可选 `type`（`exe` 或 `file`）。 |
| `environment` | `Environment` | 子进程环境变量映射；不序列化到 JSON。 |
| `others` | `Others` | 引擎专用的扩展设置。 |
| `working_directory` | `WorkingDirectory` | 引擎工作目录。 |
| `proxy_url` | `ProxyURL` | 可选的绝对 `http`、`https` 或 `socks5` URL。 |

运行时字段 `Runtime` 不属于 YAML 或 JSON 配置。它用于调用方保存解析后的二进制和插件目录，以及代理继承状态。

## YAML 示例

```yaml
nuclei:
  enabled: true
  check_timeout_seconds: 30
  binary_path:
    linux_amd64: "${APP_DIR}/third/nuclei/nuclei"
    windows_amd64: "${APP_DIR}/third/nuclei/nuclei.exe"
  config_path: "${APP_DIR}/configs/nuclei.yaml"
  working_directory: "${APP_DIR}"
  plugins_dir:
    - name: official-templates
      path: "${APP_DIR}/data/nuclei-templates"
      required: true
    - name: local-templates
      path: "${APP_DIR}/data/local-templates"
      required: false
  dependencies:
    - chrome
    - path: ./rules.yaml
      type: file
  environment:
    NUCLEI_CACHE: "${ENGINE_DIR}/.cache"
  proxy_url: "http://127.0.0.1:8080"
  others:
    rate_limit: 150
```

`binary_path` 保留旧式平台路径字符串，并允许平台值使用对象形式。旧字符串等价于只配置 `program`：

```yaml
binary_path:
  windows_amd64: "${APP_DIR}/third/tool.exe"
  linux_amd64:
    program: "${APP_DIR}/third/tool"
    download: https://downloads.example.test/tool.tar.gz
    checksum: sha256:https://downloads.example.test/tool.tar.gz.sha256
    ziptype: auto
    version_args: ["--version"]
    version_regex: 'v?[0-9]+(\.[0-9]+)+'
```

对象形式要求 `program`；`download`、`checksum`、`ziptype`、`version_args` 和 `version_regex` 可选。`checksum` 是调用方使用的校验值或校验文件 URL，格式由下载调用方解释。下载地址只允许绝对 HTTP 或 HTTPS URL。`version_args` 是独立 argv 参数列表，由 `os/exec` 直接传给程序，不经过 shell。配置 `version_regex` 时，版本值是输出中的首个完整匹配；正则为空时使用清理 ANSI 控制符和换行后的完整输出，并裁剪为最多 20 个 Unicode 字符。

`BinaryPaths.Current()` 仍返回当前平台的程序路径；`CurrentEntry()` 和 `ForEntry()` 可读取结构化条目。表达式在配置解析阶段会作为普通字符串保留。由调用方使用 [`enginepaths`](../enginepaths/README.md) 解析路径和进程环境变量。

## 规范化、选择平台路径和校验

```go
import (
	"fmt"

	"github.com/winezer0/processkit/engineconfig"
)

func currentEngineBinary(config engineconfig.EngineConfig) (string, error) {
	config = config.Normalize()
	if err := config.Validate(); err != nil {
		return "", err
	}

	binary, platformKey := config.BinaryPaths.Current()
	if binary == "" {
		return "", fmt.Errorf("binary_path.%s is not configured", platformKey)
	}
	return binary, nil
}
```

`BinaryPaths.For(goos, goarch)` 可查询指定平台，`Current()` 查询当前运行平台。校验接受当前尚未发布的 Go 平台组合，但键必须由小写字母和数字组成，并以 `_` 分隔；每个配置的二进制路径必须非空。

`EngineConfig.Validate()` 会聚合超时、二进制键和值、插件目录项以及代理 URL 的格式错误。它不验证二进制或目录是否存在。`EngineFieldError` 保留出错字段名并支持 `errors.Is` / `errors.As`；`PrefixEngineFieldErrors` 可为嵌套配置错误添加字段前缀。

`plugins_dir` 继续接受旧式字符串路径；非空字符串等价于一个必需路径。新配置可使用列表，每项包含 `path`，可选 `name` 和 `required`。未指定 `required` 时默认为 `true`；未指定 `name` 时错误使用列表下标定位。名称在同一列表中必须唯一，命名条目的错误会使用名称定位。`PathEntries.NormalizePathEntries` 会清理路径并兼容旧式字符串值。`PathEntries.CheckPaths` 可在解析路径后按文件、目录或任意目标类型检查条目，并遵循 `required` 标记。

`dependencies` 复用 `PathEntries` 的字符串简写和列表形式。列表可写字符串路径或包含 `path`、`type` 的对象；只有 `type: exe` 视为可执行依赖，缺省或其他值按普通文件处理。依赖路径必须非空，存在性和文件类型由 `enginepaths.ValidatePaths` 检查。

## 路径格式与默认值

`plugins_dir` 和 `dependencies` 都接受单个路径字符串，也接受列表。列表可以混合字符串路径和对象；对象形式为：

```yaml
dependencies:
  - chrome
  - path: ./rules.yaml
    type: file
```

`binary_path` 和 `type: exe` 依赖的裸命令名均按当前工作目录、宿主程序目录、系统 `PATH` 的顺序查找。显式绝对路径直接检查，不回退到其他位置；带目录的相对路径按当前工作目录和宿主程序目录等候选位置查找。`dependencies` 中每项默认必需。缺省或不支持的依赖类型值（包括非字符串值）均按 `file` 处理。两类依赖都要求解析结果是普通文件；检查路径不会启动依赖程序。

主要默认值如下：

| 设置 | 默认值 | 说明 |
| --- | --- | --- |
| `enabled` | `true` | `EnabledByDefault()` 将未设置的值视为启用。 |
| `check_timeout_seconds` | `30` 秒 | `Normalize()` 将 `0` 规范化为 30；有效范围为 1–300。 |
| `plugins_dir[].required` | `true` | 缺失时按必需目录处理。 |
| `dependencies[].type` | `file` | 只有明确写 `exe` 才按可执行程序查找。 |
| `dependencies[]` | 空列表 | 不声明依赖时不执行依赖检查。 |

将配置传入路径解析时，需要显式转交依赖列表，例如 `EnginePathsConfig{Dependencies: config.Dependencies, ...}`；仅在 `EngineConfig` 中声明依赖不会自动触发路径检查。

当前文档通过 YAML 示例展示配置写法，并在字段表和本节说明默认值；它没有单独定义 Markdown 排版或代码风格规范。

## 导入路径

```text
github.com/winezer0/processkit/engineconfig
```
