# Godiff

简体中文 | [English](README.md)

**在变更发生的地方审查它 — 在快速的原生窗口里，编程代理就在你身旁。**

Godiff 是一款桌面端的本地 Git Diff 审查与提交工具，用 Go 与
[MyGo](https://mygo.egoist.dev/) 原生 UI 编写 — 没有 WebView、没有
JavaScript。它是 [codiff](https://github.com/nkzw-tech/codiff) 的重实现，
保留了 Codiff 的审查内核，并在此之上增加了就地编辑、完整 Git 工作流，
以及围绕你机器上已有 Agent CLI（Claude Code、Codex、OpenCode、Pi、
Antigravity）构建的 AI 工作台。

![Godiff 分屏审查未提交变更](docs/screenshots/app-light-zh.png)

## 亮点

- **原生且即时。** 每个仓库一个 GPU 绘制的窗口，系统字体、菜单、深色
  模式与毛玻璃原生集成。Diff 渲染、语法高亮与单词级标记全部在本地完成，
  任何数据都不上传。
- **审查、编辑、提交 — 不离开 Diff。** 工作区文件可就地编辑，按文件或
  代码块暂存/取消暂存，选定文件提交；其余已暂存内容保持暂存。
- **评论能真正送达。** 点击任意行写评论，一键连同 Diff 上下文复制为
  Markdown — 交给 Agent 或同事；在 GitHub PR / GitLab MR 上相同的评论
  直接提交为正式审查。
- **是工作台，不是一个按钮。** 带可导航发现的结构化 AI 审查、分步导览、
  单文件问 AI、以及把发现变成工作区内已验证修改的 AI Fix；每次运行都
  是可从历史重新打开的已保存会话。
- **需要时就是 Git 客户端。** 分支、标签、stash、reflog、cherry-pick、
  revert、rebase、merge，以及带 ahead/behind 状态的 fetch/pull/push，
  全在受影响 Diff 的身旁。
- **双语且属于你。** 完整的中英文界面、主题齐备（内置 Licht/Dunkel、
  预设与自有 Zed 主题文件），快捷键可重映射。

## 功能特性

### 审查变更

- 在统一滚动的表面上以文件卡片（粘性标题与迷你地图）审查相对 `HEAD`
  的已暂存、未暂存与未跟踪文件；也可切换为分开的**已暂存** /
  **未暂存**区块。
- 分屏与统一 Diff，含语法高亮、单词级变更标记、未变更行展开、图片
  Diff 与 Markdown 预览（内置原生 Mermaid 图表渲染，支持缩放与源码切换）。
- 工作区文件可在 Diff 中**就地编辑**并用 ⌘S 保存；支持按文件、按代码块
  及**按选中行**暂存/取消暂存/丢弃；支持逐块与整文件合并冲突解决；
  选定文件提交支持 Amend、`--signoff`、`--no-verify` 与 AI 起草提交信息。
- **文件历史与 Git Blame**：在文件菜单中直接查看单文件提交历史或逐行
  Blame 追溯，点击提交 SHA 即可跳转审查。
- **已阅**跟踪：标记已阅后文件折叠，再次变化才展开。生成文件（锁文件、
  `*.min.js`、`linguist-generated` 等）与依赖目录默认折叠；AI 运行可
  跳过噪音文件。
- 轻量定义跳转：在标识符上按 <kbd>F12</kbd> 或 ⌘点击跳转到可能的本地
  定义 — 无需 LSP。
- 在 Diff 中查找（⌘F）、跨文件搜索与替换（⌘⇧F，支持区分大小写、正则
  表达式、差异块/完整文件范围切换）、文件过滤（⌘P）与命令面板（⌘K）。
- 工作区在磁盘上变化时（编辑器保存、外部提交），Godiff 不会覆盖你的
  工作：普通变化只弹出可关闭的提示横幅（含变化文件摘要），重新加载采用
  增量合并并保留阅读状态，未保存编辑永不被覆盖，外部 `HEAD` 移动仅在
  无脏文件时自动重载；窗口失焦时轮询退避，重新聚焦立即检测。
- 文件树可按目录、类型或 AI 批注分组，含每文件状态、计数、已阅标记
  与脏标记；生成文件分组在侧栏页脚汇总。

### Git 工作区

- 带提交图的历史记录：按主题/作者/SHA 过滤；单选或多选提交（组合
  Diff 实时更新且与顺序无关）、修改 `HEAD` 提交说明（Reword）、一键
  压缩（Squash）顶部连续提交、与分支对比、切换标签（分离头）、一键
  返回工作区。
- 分支（本地与远程）、标签、stash 与 **Git Worktree** 一棵树：从任意
  提交新建分支、merge、cherry-pick、revert、rebase、重命名、删除（强制
  删除与删除远程分支都会先确认）、推送标签、stash 的 apply/pop/drop、
  新建/打开/移除关联 Worktree，以及通过 reflog 撤销（`HEAD@{1}` 混合重置）。
- 分支卡片上 fetch / pull / push，显示 ahead/behind 数量；拉取策略
  （合并或变基）可配置。冲突与进行中的操作会以横幅形式给出继续/中止
  入口。

### Pull 与 Merge Request

- 浏览 GitHub PR 与 GitLab MR（⌘3），支持「开放 / 我的 / 草稿 / 已关闭」
  筛选；支持直接创建 PR / MR（可由 AI 生成标题与描述）、一键检出 PR/MR
  分支到本地，或按编号（`--pr 123`）、`owner/repo#123` 或完整 URL 打开。
  提交在本地拉取，PR 像本地变更一样阅读。
- 行内审查线程与讨论：回复、解决、查看 GitHub CI 检查与 GitLab 流水线
  任务、按单次提交筛选、合并 PR / MR、提交审查 —— Comment / Approve /
  Request changes 三种动作**各自保留独立的摘要草稿**直至提交。

### AI 审查、导览与修复

Godiff 以本地子进程的方式驱动你机器上已安装的 Agent CLI，不向任何
其他地方发送数据。

- **代码审查**（⌘⇧I）：对当前范围的结构化审查 —— 摘要、分组文件、
  文件说明与行内发现。在 Diff 中可用发现条或 <kbd>N</kbd> / <kbd>⇧N</kbd>
  逐条浏览，每条发现都可定位回确切代码位置。
- **变更导览**（`-w`、⌘⇧W）：由 Agent 生成的叙事式分步导览，从入口
  到细节；每步有独立的已读状态，切换范围不丢进度。
- **AI Fix**：把 AI 审查发现或**你手写的行内审查评论**直接交给 Agent
  在工作区修复并验证，结果在会话中报告。
- **问 AI**：支持针对单个文件、选中代码行或整个当前 Diff 范围提问，
  对话历史按仓库持久化保存。
- **Agent 亲笔导览**：仓库内工作的 Agent 可带着自身会话上下文亲笔写
  导览：`godiff --walkthrough-guide` 打印写作指南与 Schema，
  `godiff --walkthrough-file <path>` 把它写好的 JSON 打开为已保存会话
  （`--walkthrough-session <id>` 可关联其会话 ID）。
- **会话与历史**（AI 工作台，⌘4）：每次审查与导览按范围独立保存；
  重新生成期间旧结果继续可读，完成后通过「查看最新结果」切换。历史
  按范围分组，可按 SHA、主题与摘要检索，也可只看多提交组合。失败、
  取消与应用退出导致的中断都会保留状态。
- **模型与推理强度**：模型目录从各 Agent CLI 动态发现（Codex、
  OpenCode、Pi、Antigravity；Claude 使用其模型别名）。模型选择
  **按代理独立保存**；Codex、Claude、Antigravity 可固定推理强度
  （Codex 等级来自其目录中该模型的可用等级）。所选模型不可用时，
  运行会自动以默认模型重试一次并清除失效选择。
- **计划审查**：`--plan <file.md>` 打开 Markdown 实施计划，作为可审查、
  可评论的文档。**Godiff → Install Agent Skill…** 为检测到的每个
  Agent（Claude Code、Codex、OpenCode、Pi、Antigravity）安装
  `godiff` Skill。

### 分享

- `--share [out.html]`（或 **File → Export Shareable HTML…**）导出含
  Diff、评论、审查与导览的单个自包含 HTML 文件 — 随处打开，无账号、
  无网络。
- 审查评论连同 Diff 上下文复制为 Markdown（`copyCommentsOnClose` 还可
  让窗口关闭时一并复制）。

## 快速开始

从源码（Go 与 MyGo 工具链均经 `go tool`）：

```sh
go run .                                  # 审查当前所在仓库
go run . ~/work/my-project                # …或另一个仓库
go tool mygo dev                          # 本地开发热重载
go tool mygo build                        # 在 build/ 生成 Godiff.app 与 .dmg
```

也可以在应用内安装 `godiff` 命令（**Godiff → Install Command Line
Tool…**），像普通 CLI 一样使用。无仓库打开应用时会显示欢迎窗口，
列出最近打开的仓库。

## 使用方法

```text
godiff [<commit> | <branch> | <a..b> | <pr/mr> | <plan.md>] [<path>]
```

| 调用 | 打开什么 |
|---|---|
| `godiff` | 当前仓库的未提交变更 |
| `godiff HEAD~1` | 某个提交（对照第一父提交） |
| `godiff main` | 工作区与自 `main` 分叉处对比 |
| `godiff a..b` / `godiff a...b` | 任意提交范围 |
| `godiff -w` | 目标的 AI 变更导览模式 |
| `godiff --commit <ref>` / `--branch <ref>` / `--range <a..b>` | 上述形式的显式写法 |
| `godiff --pr 123`（也可用 `godiff pr 123`、`godiff owner/repo#123`、PR 链接） | GitHub Pull Request |
| `godiff --mr 23`（也可用 `godiff mr 23`、`godiff group/repo!23`、MR 链接） | GitLab Merge Request |
| `godiff --plan <file.md>`（也可用 `godiff PLAN.md`） | Markdown 计划文件 |
| `godiff --agent <name>` | AI 功能所用代理：`claude`、`codex`、`opencode`、`pi`、`agy` |
| `godiff --share [out.html]` | 导出独立 HTML 并退出 |
| `godiff --walkthrough-guide` | 打印导览写作指南并退出 |
| `godiff --walkthrough-file <path> [--walkthrough-session <id>]` | 打开 Agent 亲笔写的导览 |
| `godiff --completions <bash\|fish\|zsh>` | 打印 Shell 补全并退出 |
| `godiff --cwd <dir>` | 相对路径解析的基准目录 |
| `godiff <path>` | 另一个仓库（各自独立窗口） |

Shell 补全可补全参数、代理名，以及在仓库内时的分支名、标签与近期
提交：

```sh
godiff --completions zsh > "${fpath[1]}/_godiff"          # zsh
godiff --completions bash > ~/.local/share/bash-completion/completions/godiff
godiff --completions fish > ~/.config/fish/completions/godiff.fish
```

### 快捷键

| 按键 | |
|---|---|
| <kbd>⌘K</kbd> | 命令面板 |
| <kbd>⌘P</kbd> | 过滤文件 |
| <kbd>⌘1</kbd> | 变更 |
| <kbd>⌘2</kbd> | Git 工作区 |
| <kbd>⌘3</kbd> | Pull Request 与 Merge Request |
| <kbd>⌘4</kbd> | AI 工作台 |
| <kbd>⌘⇧B</kbd> | 切换侧边栏 |
| <kbd>⌘,</kbd> | 设置 |
| <kbd>⌘O</kbd> | 打开仓库 |
| <kbd>⌘⇧C</kbd> | 打开提交 |
| <kbd>⇧/</kbd> | 全部快捷键 |
| <kbd>⌘F</kbd> | 在 Diff 中查找 |
| <kbd>⌘⇧F</kbd> | 跨文件搜索 |
| <kbd>⌘S</kbd> | 保存就地编辑 |
| <kbd>F12</kbd> | 跳转到定义（也可 ⌘点击） |
| <kbd>J</kbd> | 下一个代码块 |
| <kbd>K</kbd> | 上一个代码块 |
| <kbd>Enter</kbd> | 在光标所在行添加评论 |
| <kbd>⌥Z</kbd> | 切换自动换行 |
| <kbd>⌘⇧O</kbd> | 在编辑器中打开文件 |
| <kbd>⌘R</kbd> | 刷新变更 |
| <kbd>⌘=</kbd> | 放大代码字体 |
| <kbd>⌘-</kbd> | 缩小代码字体 |
| <kbd>⌘0</kbd> | 重置代码字体 |
| <kbd>⌘⇧I</kbd> | AI 代码审查 |
| <kbd>⌘⇧W</kbd> | 切换 AI 变更导览 |
| <kbd>N</kbd> | 下一条审查发现 |
| <kbd>⇧N</kbd> | 上一条审查发现 |
| <kbd>⌘⇧Enter</kbd> | 提交 |
| <kbd>⌘⇧M</kbd> | 复制评论为 Markdown |

快捷键面板（⇧/）可搜索，且与下方生效绑定始终保持一致。

## 配置

设置位于 `$GODIFF_CONFIG_DIR/godiff.jsonc`、
`$XDG_CONFIG_HOME/godiff/godiff.jsonc` 或 `~/.godiff/godiff.jsonc`
（**Godiff → Open Config File…**）。文件为 JSONC（可写注释与尾随
逗号），除注明外，修改后即时生效。

| 字段 | 默认值 | 说明 |
|---|---|---|
| `codeFontFamily` | `""` | 代码字体名；空为系统等宽字体栈 |
| `codeFontSize` | `13` | 代码字号，10–32 |
| `copyCommentsOnClose` | `false` | 窗口关闭时复制评论为 Markdown |
| `diffStyle` | `"split"` | `"split"`（分屏）或 `"unified"`（统一） |
| `diffSplitPercent` | `0` | 分屏位置百分比；0 为 50/50 |
| `editorCommand` | `""` | `{file}`、`{line}`、`{repo}` 会被替换 |
| `githubToken` | `""` | 空时依次使用 `gh auth login`、`$GH_TOKEN` / `$GODIFF_GITHUB_TOKEN` |
| `gitlabToken` | `""` | 空时使用 `$GITLAB_TOKEN` / `$GL_TOKEN` 或 `glab` |
| `gitlabTokens` | `{}` | 按主机存放的 GitLab token（主机 → token） |
| `aiAgent` | `""` | `claude`、`codex`、`opencode`、`pi`、`agy`；空为第一个已安装的 |
| `aiModel` | `""` | 各代理共享的兜底模型；空为代理默认模型 |
| `claudeModel` / `codexModel` / `openCodeModel` / `piModel` / `agyModel` | `""` | 按代理的模型；设置后覆盖 `aiModel` |
| `codexReasoningEffort` | `""` | `low`、`medium`、`high`、`xhigh`、`max`、`ultra`（以目录为准） |
| `claudeReasoningEffort` | `""` | `low`、`medium`、`high`、`xhigh`、`max` |
| `agyReasoningEffort` | `""` | `none`、`low`、`medium`、`high`、`xhigh`、`max` |
| `walkthroughPrompt` | `""` | 导览生成的额外指令 |
| `reviewCommentsPrefix` | `"# Address these Review Comments"` | 复制评论的标题 |
| `sidebarPosition` | `"left"` | `"left"`（左）或 `"right"`（右） |
| `showWhitespace` | `false` | 在 Diff 与计数中显示仅空白变更 |
| `ignoreWhitespace` | `false` | 在 Diff 中忽略空白差异 |
| `expandUnchanged` | `false` | 显示完整文件，而非折叠未变更行 |
| `splitStagedUnstaged` | `false` | 已暂存与未暂存分为独立区块 |
| `markdownPreview` | `false` | Markdown 文件默认以预览模式打开 |
| `markdownOpenAsDiff` | `false` | 在可预览视图中也以 Diff 打开 Markdown |
| `skipNoiseFiles` | `true` | AI 运行时跳过锁文件/生成文件 |
| `hideEditHint` | `false` | 就地编辑提示已关闭（内部状态） |
| `pullRebase` | `false` | 拉取时变基而非合并 |
| `theme` | `"system"` | `"system"`、`"light"` 或 `"dark"` |
| `codeTheme` | `""` | 内置名（`github`、`catppuccin`、`tokyo-night`）、Zed 主题路径，或 `{"light": "…", "dark": "…"}` |
| `wordWrap` | `false` | 换行显示长 Diff 行 |
| `language` | `""` | `""`（跟随系统）、`"en"` 或 `"zh-CN"` |

打开文件时依次使用 `$GODIFF_EDITOR` 或 `editorCommand`（替换
`{file}`、`{line}`、`{repo}`），否则尝试 VS Code，再交给系统默认
应用。公开 PR 无需 token 即可读取；评论、私有 PR 审查或 GitLab
实例需要上述 token。

### 快捷键绑定

每个快捷键都可在顶层 `keymap` 对象中重映射 — 快捷键 ID 到绑定，
修饰符在前（`Mod`、`Ctrl`、`Alt`、`Shift`），按键在最后：

```jsonc
{
  "keymap": {
    "command-bar": "Mod+Shift+p",
    "find": "Mod+g"
  }
}
```

ID 与注册表一致（`command-bar`、`filter`、`tab-files`、`tab-git`、
`tab-pulls`、`tab-ai`、`toggle-sidebar`、`settings`、`open-folder`、
`open-commit`、`shortcuts`、`find`、`global-search`、`save`、`def`、
`next-hunk`、`prev-hunk`、`add-comment`、`toggle-wrap`、`open-editor`、
`refresh`、`font-up`、`font-down`、`font-reset`、`ai-review`、
`ai-walkthrough`、`next-note`、`prev-note`、`commit`、`copy-comments`）。
按键可用字母、数字、标点、`F1`–`F12` 或 `Enter`、`Escape`、`Space`、
`ArrowUp` 等名称。无法解析的绑定、或与更早快捷键冲突的绑定会保持
默认。修改后重启生效；快捷键面板与菜单始终显示生效绑定。

## AI 代理

Godiff 以本地子进程运行在本机 `PATH` 与常见安装位置找到的 Agent
CLI。选择顺序：`--agent`、`aiAgent`、然后按 Claude Code、Codex、
OpenCode、Pi、Antigravity 的顺序取第一个已安装的。

| 代理 | 模型来源 | 推理强度传参 |
|---|---|---|
| Claude Code（`claude`） | `fable`、`opus`、`sonnet`、`haiku` 别名 | `--effort` 等级 |
| Codex（`codex`） | `codex debug models` 目录发现 | `model_reasoning_effort`（以目录为准） |
| OpenCode（`opencode`） | `opencode models`、配置与最近模型状态 | 沿用 OpenCode 自身 variant 状态 |
| Pi（`pi`） | `pi --list-models` | 使用代理默认 |
| Antigravity（`agy`） | `agy models` | `--effort` 等级 |

首次使用前请为各 CLI 登录一次（`claude`、`codex` 等）。Godiff 发出
的数据只经由你所选的 Agent CLI 与 PR/MR 工作的 GitHub/GitLab API
离开本机。

## 开发

```sh
go tool mygo dev          # 运行应用，边改边重建
go test ./...             # 包含无窗口运行的视图测试
go tool mygo build        # 在 build/ 生成 Godiff.app 与 .dmg
go run ./tools/genicon    # 把 resources/icon.svg 渲染为应用图标
go run ./tools/genfileicons <@pierre/trees package>  # 更新文件图标
```

环境变量：`GODIFF_CONFIG_DIR`（配置/状态目录）、`GODIFF_EDITOR`、
`GODIFF_CAPTURE=<png>`（加载后保存窗口截图并退出；加
`GODIFF_CAPTURE_SETUP=commit|history|palette|find|pulls|ai|settings|shortcuts|refresh`
可预先摆好画面）、`GODIFF_SNAPSHOTS=<dir>`（测试时保存视图 PNG）、
`GODIFF_DEBUG=1`（记录每条 git 命令耗时、构建超过 4ms 的帧与主线程
等待超过 30ms 的情形）、`GODIFF_NAME=<name>`（与已安装应用并行运行）、
`GODIFF_STARTUP_PROFILE=<file>` 与 `GODIFF_CPUPROFILE=<file>`（CPU
profile）。

代码分工如下：

- `internal/git`：通过 `git` 命令访问仓库 — 变更、历史、提交、生成
  文件、文件内容（`git cat-file --batch`）与 Git 工作流操作。
- `internal/diff`：解析补丁与单词级差异。
- `internal/highlight`：基于 Chroma 的语法高亮。
- `internal/agent`：编程代理后端（审查、导览、修复、问答、提交信息）
  及其模型目录。
- `internal/share`：独立 HTML 导出。
- `main` 包：窗口与各视图（`view.go`、`sidebar.go`、`diffview.go`、
  `commit.go`、`palette.go`、`git_workflow.go` 等）、Diff 表面的行
  （`rows.go`）、评论、查找、设置、菜单、快捷键与补全。

## 与 Codiff 的差异

Godiff 覆盖了 Codiff 桌面审查面的全部功能，并在此基础上增加了就地
编辑、AI Fix 与完整的 Git 工作流。它刻意不做的部分：

- 没有终端界面（`codiff --tui`）：Godiff 是桌面应用，命令行打开的是窗口。
- 没有云端托管分享（`codiff.dev`、`codiff --share` 上传）：分享使用
  自包含本地 HTML 文件（`--share`），无需账号与网络。
- 没有 Rex 集成。
