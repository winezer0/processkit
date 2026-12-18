# engineconfig

`engineconfig` 定义引擎配置结构及其校验和规范化规则。它不读取配置文件，也不检查路径是否存在；路径解析与文件系统检查由 [`enginepaths`](../enginepaths/README.md) 完成。

## 配置结构

`EngineConfig` 支持 YAML 字段：`enabled`、`check_timeout_seconds`、`binary_path`、`config_path`、`ca_file`、`plugins_dir`、`dependencies`、`environment`、`others`、`working_directory` 和 `proxy_url`。运行时字段 `Runtime` 不属于 YAML 配置。

```yaml
nuclei:
  enabled: true
  check_timeout_seconds: 30
  binary_path:
    linux_amd64: /opt/nuclei/nuclei
    windows_amd64:
      program: C:/tools/nuclei.exe
      version_args: ["--version"]
      version_regex: 'v?[0-9]+(\.[0-9]+)+'
  config_path: /etc/nuclei/config.yaml
  plugins_dir:
    - name: templates
      path: /opt/nuclei/templates
      required: true
  dependencies:
    - path: /opt/nuclei/rules.yaml
      type: file
  environment:
    NUCLEI_CACHE: /var/cache/nuclei
  working_directory: /opt/nuclei
  proxy_url: https://proxy.example.test
```

`binary_path` 按 `GOOS_GOARCH` 选择。条目可以是程序路径字符串，也可以是带 `program` 的结构；结构还可包含下载地址、校验和、压缩包类型和版本探测设置。此包只保存和校验这些设置，不负责下载程序。

## 规范化与校验

```go
config := engineconfig.EngineConfig{CheckTimeoutSeconds: 0}.Normalize()
if err := config.Validate(); err != nil {
	return err
}
binary, platform := config.BinaryPaths.Current()
if binary == "" {
	return fmt.Errorf("binary_path.%s is not configured", platform)
}
```

`Normalize` 将未指定的检查超时设为 30 秒，并规范化二进制及路径条目。有效超时范围为 1–300 秒。`enabled` 未设置时，`EnabledByDefault()` 返回 `true`。`Validate` 检查字段格式、平台键、插件条目及代理 URL，但不访问文件系统。

`plugins_dir` 和 `dependencies` 兼容单个路径字符串或列表。插件条目支持 `path`、可选 `name` 和 `required`；依赖条目支持 `path` 和可选 `type`（`exe` 或 `file`）。条目路径是否存在及类型是否匹配由 `enginepaths.ValidatePaths` 检查。

字段规则：

| 字段 | Go 类型 | 行为 |
| --- | --- | --- |
| `enabled` | `*bool` | 未设置时 `EnabledByDefault()` 为 true。指针用于区分未设置与显式 false。 |
| `check_timeout_seconds` | `int` | `Normalize()` 将 0 设为 30；校验范围 1–300 秒。 |
| `binary_path` | `BinaryPaths` | 以 `GOOS_GOARCH` 为键；字符串是旧式路径，映射条目须含 `program`。 |
| `config_path`、`ca_file` | `string` | 引擎配置文件与 CA 文件路径；本包不检查存在性。 |
| `plugins_dir`、`dependencies` | `PathEntries` | 单路径或列表；目录/依赖检查由 `enginepaths` 执行。 |
| `environment` | `map[string]string` | 子进程环境覆盖项，不序列化为 JSON。 |
| `others` | `map[string]any` | 引擎专属扩展设置。 |
| `working_directory` | `string` | 子进程工作目录。 |
| `proxy_url` | `string` | 可选代理 URL 或受支持的分享链接，由共享 [`proxy`](../proxy/README.md) 包校验；传入引擎前应调用 `proxy.NormalizeURL` 得到规范 URL。 |

### 平台二进制条目

结构化二进制支持调用方用于安装/探测流程的可选元数据：

```yaml
binary_path:
  linux_amd64:
    program: "${APP_DIR}/third/tool"
    download: https://downloads.example.test/tool.tar.gz
    checksum: sha256:...
    ziptype: auto
    version_args: ["--version"]
    version_regex: 'v?[0-9]+(\.[0-9]+)+'
```

支持 `Program()`、`Download()`、`Checksum()`、`ZipType()`、`VersionArgs()` 和 `VersionRegex()` 读取条目。下载字段只接受绝对 HTTP(S) 地址；下载、校验和解包由调用方实现。`Current()`/`For(goos, goarch)` 返回程序路径与平台键；`CurrentEntry()`/`ForEntry()` 返回完整条目及平台键。校验允许当前 Go 尚未支持的平台键，但要求键形如小写 `goos_goarch`。

### 路径条目

```yaml
plugins_dir:
  - name: official
    path: "${APP_DIR}/data/templates"
    required: true
dependencies:
  - chrome
  - path: ./rules.yaml
    type: file
```

字符串简写以及对象中的 `required` 默认均为 true；空白路径无效。插件名称可省略，但指定后在同一列表中必须唯一。依赖仅 `type: exe` 按可执行文件查找，其余（包括省略）均按普通文件处理。`PathEntries.CheckPaths(kind, owner, field)` 可直接检查已解析路径；缺失的可选项被忽略，其余文件系统错误和类型不符会返回带字段位置的 `EngineFieldError`。用 `errors.Is`、`errors.As` 检查错误，或用 `PrefixEngineFieldErrors` 添加外层配置路径。

## 导入路径

```text
github.com/winezer0/processkit/engineconfig
```
