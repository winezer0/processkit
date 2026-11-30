# expand

`expand` 按调用方提供的变量表展开字符串中的变量，并可选择展开系统环境变量和主目录。默认不会读取进程环境。

## 用法

```go
value, err := expand.Expand(
	"${APP_DIR}/bin/${TOOL}",
	map[string]string{"APP_DIR": "/srv/app", "TOOL": "scanner"},
	false, // 不读取系统环境变量
	false, // 不展开 ~ 主目录前缀
)
if err != nil {
	return err
}
```

`Expand(input, variables, expandEnv, expandHome)` 返回展开后的字符串或错误。变量名需符合包定义的名称格式；可用调用方变量覆盖内置变量。内置变量提供应用目录、用户主目录、临时目录及路径分隔符等运行环境值。

内置变量包括 `HOME_DIR`、`HOME_CONFIG_DIR`、`TEMP_DIR`、`USER_CONFIG_DIR`、`USER_CACHE_DIR`、`NOW_WORK_DIR`、`NOW_EXE_PATH` 和 `NOW_EXE_DIR`。保留名称不能被调用方覆盖。`APP_DIR` 和 `ENGINE_DIR` 不是此包的内置变量；需要时由调用方传入变量 map（例如 `enginepaths` 会提供它们）。`expand.Expand` 不会自动把结果转成绝对路径，也不检查目标是否存在；可结合 [`pathresolver`](../pathresolver/README.md) 做路径解析和类型检查。

将 `expandEnv` 设为 `true` 会读取环境变量；未设置的环境变量会展开为空字符串。将 `expandHome` 设为 `true` 可展开 `~` 路径前缀。用于路径或命令参数前，请检查必需变量是否有值。

未定义的普通变量会返回错误，避免静默生成错误路径。变量名由字母、数字或下划线组成。调用方 map 的值不能为空，环境变量启用查找时，未设置变量会替换为空字符串。变量值中的变量不会递归展开；如需多步替换，请由调用方明确控制顺序。环境读取和主目录展开均由布尔参数显式启用，便于测试和避免意外依赖运行环境。

导入路径：`github.com/winezer0/processkit/expand`。
