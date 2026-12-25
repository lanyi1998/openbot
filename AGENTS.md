## 文档索引

- [目录结构](docs/目录结构最佳实践.md)
- [前端开发](docs/前端开发.md)

## 约定

- 前端工程位于本仓库 `web/` 目录，同一个 Vite 工程产出 `/`（聊天）和 `/admin/`（后台）两个 SPA。
- 构建产物输出到 `server/web/dist`，由 Go `go:embed` 内嵌进单个可执行文件。
- 后台接口位于 `/api/v1/admin/*`，使用管理员 JWT（`Authorization: Bearer`）。
- 修改前端后先在 `web/` 执行 `pnpm build:server`，再编译或测试 Go 代码。
- 前端国际化位于 `web/src/lib/i18n/`，界面文本使用 `t()`；新增语言只需在 `web/src/lib/i18n/locales/` 添加 `<语言代码>.ts` 并在 `messages` 中提供翻译，组件无需修改。
- 禁止读取任何 `.env` 文件。
