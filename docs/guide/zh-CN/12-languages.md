# 语言

<!-- i18n-source: docs/guide/en/12-languages.md sha256:917eba5d8def -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/12-languages.md](../en/12-languages.md)（版本 `917eba5d8def`，2026-12-21）。

GUI、手机配对页面和 VS Code 扩展支持五种语言：英语、简体中文（`zh-CN`）、日语（`ja`）、韩语（`ko`）和西班牙语（`es`，中性拉丁美洲西班牙语）。本章介绍语言如何选择、哪些内容有意保留英文，以及如何把一个文件放进文件夹来添加你自己的语言或修正内置语言。

## 谁来翻译

Claude 从英文翻译，并且**以英文为准**：当译文与英文原文不一致时，以英文为准。语言菜单中也这样说明（“翻译由 Claude 完成；以英文为准”），而且文档的每个翻译页面开头都有一条说明，注明对应的英文页面及其翻译所依据的版本。欢迎以 pull request 提交修正。

## 选择语言

### 在 GUI 中

GUI 按以下顺序选择：

1. 你在工具栏的语言菜单中选择的语言（以 `pm.lang` 保存在此浏览器的 `localStorage` 中）；
2. 浏览器首选语言中第一个可用的语言（`zh-TW`、`zh-HK` 和其他中文变体会使用简体中文，除非[安装](#添加或修正语言)了该变体的文件，例如 `zh-TW.json`）；
3. 英语。

菜单列出内置语言以及任何[由你添加](#添加或修正语言)的语言，后者标记为“用户提供”并显示各自的翻译程度；你修正过的内置语言标记为“含本地修改”。日期和数字遵循所选语言。如果你选择的语言已不再可用（其文件已被删除），则回退到浏览器的选择。

### 在配对页面上

`/pair` 和 `/setup`（[手机和其他设备](02-capturing.md#手机和其他设备)）遵循手机或浏览器的语言（`Accept-Language`），每个页面底部的切换链接会设置 `?lang=<code>`，例如 `http://192.168.1.5:9090/setup?lang=ja`。GUI 工具栏中的 **配对手机** 会以 GUI 的语言打开 `/pair`。

### VS Code

扩展遵循 VS Code 的显示语言（命令面板 → *配置显示语言*）；无需任何设置。它只支持五种内置语言：添加到 Peeling Machine 实例的语言文件不会传到扩展，因为 VS Code 只从扩展内部的文件加载扩展的命令名和设置名。

## 哪些内容保留英文

为了让脚本、CI 和智能体可以依赖这些内容，也为了让错误信息便于搜索：

- 命令行输出、日志、API 的错误信息和 MCP 服务器的输出；
- 筛选查询语法及其关键字（`host:`、`status:` 等）以及键盘按键；
- HTTP 方法、状态文本，以及 header、proxy、TLS、CA、JWT、HAR、WebSocket 等技术术语；
- GUI 写入共享设置的内容，例如重写规则文件中的限速规则名 `Throttle: Slow 3G`；
- 你的流量：header、body、host 按原样显示；
- 开发者文档（`docs/api.md`、`docs/ci.md` 等）。

## 添加或修正语言

Peeling Machine 实例会从一个文件夹读取额外的语言文件，即 `--locales <dir>`，默认是 CA 文件夹中的 `locales`（`~/.peeling-machine/locales/`）。默认文件夹不存在也没关系。

```bash
peeling-machine --locales ~/.peeling-machine/locales
```

- 文件夹中的每个 `<code>.json` 是一种语言：`vi.json` 添加越南语，`zh-TW.json` 添加繁体中文，`es-ES.json` 添加西班牙的西班牙语。
- 内置语言的文件（`ja.json`）会逐个键地修正它：文件中有的键优先，其余保持内置。
- 文件中没有的键，或因无效而被丢弃的键，会回退到该语言的内置翻译（如果有），再回退到英文。一个只完成一半的文件也能用。
- `en.json` 会被忽略并给出警告：英文是源语言。
- 文件夹会被监视：修改后的文件无需重启即可生效（已打开的 GUI 标签页在下次重新加载或你再次选择该语言时看到它）。有问题的修改会保留上一版本并警告一次；删除文件会移除该语言。
- 一个文件夹为打开此实例的每台设备提供服务，包括手机。

### 从模板开始

```bash
peeling-machine locales template vi > ~/.peeling-machine/locales/vi.json
```

`template <code>` 输出一个待填写的文件：包含每个键，值为英文原文。`--from <builtin>` 改为从某个内置翻译开始（`peeling-machine locales template es-ES --from es`）。

文件分为四部分：`meta`（语言的 `code`、用该语言自身书写的 `name`、`english_name`，以及 `translator`：你的名字或 `community`）、`gui`（GUI 的文本）、`pages`（配对页面的文本）和 `source`（每条翻译所依据的英文文本，由 `template` 填写）。`{name}` 占位符要与英文原文完全一致；值可以是复数形式（`one`、`few`、`many`、`other` 等；`other` 是必需的）。

### 检查

```bash
peeling-machine locales check ~/.peeling-machine/locales/vi.json
peeling-machine locales list
```

`check <file>` 报告缺失的键、自翻译以来英文原文已更改的键（过期），以及将被丢弃的键及其原因，并给出该语言的翻译程度；文件有错误或有键会被丢弃时以 `1` 退出（缺失和过期的键不算错误）。`list` 显示实例会从文件夹加载哪些内容（用 `--locales <dir>` 指定其他文件夹），以及每种语言的完成度。完成度只计算已翻译的键：值仍与英文相同的键算作未翻译，因此刚生成的模板为 0%，在你的语言中本就保持不变的词（例如 “JSON”）也算作未翻译。

文件必须遵守的规则：

- 文件名（不含 `.json`）是 `meta.code` 中的语言代码，必须是有效的语言标签（`vi`、`pt-BR`、`zh-TW`）；
- 最大 1 MiB，有效的 JSON，除上述四部分外没有其他字段；
- 值是纯文本，每个最多 2 KiB，除换行外不含控制字符。HTML 或 markdown 会按输入原样显示，绝不会被解释；
- 值中的 `{placeholders}` 与英文中的相同。

问题会报告在实例的 stderr 上，绝不会显示在 GUI 中。

### 提交到上游

对你有用的语言可以成为内置语言：把文件以 pull request 的形式提交给项目。文件格式和步骤见 [`docs/i18n.md`](../../i18n.md)。
