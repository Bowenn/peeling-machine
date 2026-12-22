# Peeling Machine 用户指南

[English](../en/README.md) | 简体中文 | [日本語](../ja/README.md) | [한국어](../ko/README.md) | [Español](../es/README.md)

<!-- i18n-source: docs/guide/en/README.md sha256:650613977c45 -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/README.md](../en/README.md)（版本 `650613977c45`，2026-12-21）。

Peeling Machine 是一个本地 HTTP/HTTPS 调试代理：让浏览器、命令行工具、应用或手机经由它，它就会在浏览器中的 GUI 里显示每一个解密后的请求和响应。它还记录 WebSocket、原始 TCP 流和 UDP 数据报，让你重放、暂停和重写流量，并能在 CI 中无界面运行、在 VS Code 中使用以及供 AI 智能体使用。

本指南面向使用它的开发者。每一章都从一项任务出发；确切的契约（API 端点、文件 schema、每一个变量）在它所链接的[开发者文档](#开发者文档)中。

## 章节

1. [安装与首次运行](01-install.md)：构建、两个端口、在各个系统和浏览器上信任 CA、移除 CA、所有命令行参数。
2. [捕获流量](02-capturing.md)：命令行工具、浏览器、SOCKS5、WebSocket、原始 TCP 和 UDP、固定证书的应用、手机、经由另一个代理链式转发。
3. [查看请求](03-reading.md)：列表、时间线和域名视图，详情面板，body 查看器，流，解码为帧的自定义协议。
4. [查找请求](04-finding.md)：筛选栏、查询语法、分享和保存筛选、翻阅更早的历史。
5. [修改流量](05-changing.md)：重放与编辑并重放、断点与按顺序放行、重写规则与限速。
6. [工具箱、对比和快捷按钮](06-toolbox.md)：解码 base64、JWT 和时间戳，对比两个请求，一键操作，键盘按键。
7. [存储、HAR 和 cURL](07-storage.md)：在 SQLite 中保留历史、HAR 导出与导入、复制为 cURL。
8. [CI 和无界面使用](08-headless.md)：`record`、长期运行的实例、`env`、容器镜像、用脚本调用 API。
9. [VS Code](09-vscode.md)：扩展、“请求”视图、让调试会话和终端经由代理。
10. [AI 智能体（MCP）](10-mcp.md)：给智能体授予捕获内容的读取或写入权限。
11. [安全与故障排除](11-security.md)：CA 和 token 能做什么、局域网开启方式、常见问题的解决办法。
12. [语言](12-languages.md)：选择语言、添加或修正一种语言。

## 开发者文档

仅有英文版，包含契约和细节：

- [`docs/api.md`](../../api.md)：REST 和实时流 API。
- [`docs/ci.md`](../../ci.md)：无界面和 CI 使用、所有变量、容器镜像。
- [`docs/mcp.md`](../../mcp.md)：MCP 服务器的工具、参数和安全说明。
- [`docs/rewrites.md`](../../rewrites.md)：重写规则文件。
- [`docs/proxies.md`](../../proxies.md)：逐 host 的上游代理规则。
- [`docs/protocols.md`](../../protocols.md)：协议解码器。
- [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md)：VS Code 扩展。
