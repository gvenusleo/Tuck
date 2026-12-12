# Tuck

Tuck 是用 Go 和 MyGo 原生 UI 实现的 macOS 菜单栏终端。交互见 [README.md](README.md)，架构与验收项见 [docs/design.md](docs/design.md)。

## 开发约定

- 在仓库根目录用 `mise` 运行任务。修改 MyGo 相关代码前，用 `go tool mygo skills get maintenance` 查看项目锁定版本的指引。
- `internal/app` 持有终端会话。收起面板或切换标签时保留会话，异步回调按会话 ID 核对目标。
- 只在主线程更新 UI 信号。终端回调用 `mygo.App.WhenReady` 异步投递，避免与 `Terminal.Close()` 互相等待。
- 配置读写集中在 `internal/config`。测试保存行为时，将 `XDG_CONFIG_HOME` 指向临时目录的绝对路径。

## 验证

- 修改 Go 代码后运行 `mise run vet` 和 `mise exec -- go test ./...`。
- 修改原生交互后用 `mise run dev` 验证相关场景。`mise run ci` 检查格式、静态分析并打包，不含单元测试。
