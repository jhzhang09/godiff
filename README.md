# Godiff

A native, minimal, local diff viewer for reviewing Git changes and committing
them: a reimplementation of [codiff](https://github.com/nkzw-tech/codiff) in Go
with [MyGo](https://mygo.egoist.dev/)'s native UI. No webview, no JavaScript:
the window is drawn by MyGo on the GPU, with the system's fonts, accent color,
dark mode, menus and vibrancy.

<img width="1222" height="844" alt="截屏 2026-10-05 at 00 12 00 (2)" src="https://github.com/user-attachments/assets/a665076b-af70-4c70-b487-fe93b70cfa71" />


## Features

- **Review local changes**: staged, unstaged and untracked files against
  `HEAD`, in one scrolling surface of file cards with sticky headers.
- **Split and unified diffs** powered by MyGo 1.0's native `editor.DiffView`
  with syntax highlighting (codiff's Licht and Dunkel palettes), word-level
  change highlighting, unchanged line expansion, and **in-place editing & saving**
  (<kbd>⌘S</kbd>).
- **Staged & unstaged split view**: toggle between unified working-tree diffs
  against `HEAD` or separate **Staged** and **Unstaged** sections with Stage /
  Unstage actions.
- **Markdown preview & lightweight definition lookup**: toggle **Preview** on
  Markdown files (`ui/markdown`), or press <kbd>F12</kbd> (or ⌘Click) on
  an identifier to jump to local definitions without an LSP.
- **Viewed files**: marking a file viewed collapses it, and it opens again
  once it changes. Generated files (lockfiles, `*.min.js`,
  `linguist-generated`, …) and dependency folders start collapsed.
- **Review comments**: click a line, or press <kbd>J</kbd>/<kbd>K</kbd> to
  choose a hunk and <kbd>Enter</kbd>, then copy every comment as Markdown,
  with the diff around it, for an agent or a colleague.
- **Commit** the files you choose, with a subject and a summary, from the
  sidebar's Commit button. Other staged work stays staged.
- **History & ranges**: browse commits and review any of them, compare the work
  tree with a branch, or compare arbitrary `a..b` / `a...b` commit ranges.
- **GitHub Pull Requests & GitLab Merge Requests**: list open PRs/MRs
  (<kbd>⌘3</kbd>) and review any of them (`--pr` / `pr`, `--mr` / `mr`). Godiff
  fetches commits locally so they read as local changes do, with inline review
  threads/discussions, reply & resolve, and Approve / Submit Review.
- **AI review, Walkthroughs & Plan Review**: run a local coding agent (Claude
  Code, Codex, OpenCode, or Pi) for a structured review (<kbd>⌘⇧I</kbd>) or a
  step-by-step **AI Walkthrough** (`-w`, <kbd>⌘⇧W</kbd>), review Markdown
  implementation plans (`--plan <file.md>`), and install the `godiff` agent
  skill (**Godiff → Install Agent Skill…**).
- **Standalone HTML export** (`--share [out.html]` or **File → Export Shareable
  HTML…**): export a self-contained HTML5 diff/walkthrough with no external
  dependencies.
- **Find in diffs** (<kbd>⌘F</kbd>, `ui.FindBar`), a **file filter**
  (<kbd>⌘P</kbd>), and a **command bar** (<kbd>⌘K</kbd>, `ui/command`).
- Image previews of changed pictures, a file tree with change counts and
  status letters, and a banner when the work tree changes.
- Sidebar navigation selects files, directories, commits and pull requests
  on pointer press, showing the new selection as the sidebar takes focus.
  Directory disclosure and button actions activate on release.
- **File icons** of each kind of file, in its color, as codiff's file tree
  draws them: the icons of [@pierre/trees](https://www.npmjs.com/package/@pierre/trees).

## 审查、导览与分析历史

- Git 中勾选提交会直接更新组合 Diff；点击提交标题返回单提交。相同提交集合按不同顺序勾选，使用同一范围的历史。
- 详情区固定提供「差异」「代码审查」「变更导览」。切换视图或打开历史只读取结果；开始、重新生成和重试才启动 AI。
- 每次审查或导览独立保存。重新生成时旧结果继续可读，后台完成后通过「查看最新结果」切换；失败、取消和应用退出导致的中断会保留状态。
- 在审查报告中点击文件位置可查看对应差异。差异页支持用问题列表、上一条／下一条和 `N`／`⇧N` 浏览同一版本中可定位的文件说明与行内批注。「返回审查报告」恢复原筛选和阅读位置。
- 导览的步骤和已读状态按版本保存。步骤菜单可直接选章，点击代码位置后可返回原步骤。「标为已读并继续」同时记录进度，单独切换步骤只翻页。
- 「分析历史」按范围归组，可按提交 SHA、提交主题和结果摘要检索，也可只看组合。打开记录恢复范围与版本；返回恢复进入历史前的视图。
- 删除操作明确区分一次审查与一份导览。清空历史需要确认仓库和数量，并保留运行中的任务。
- 旧记录仍可阅读，无法确认的生成时间显示「时间未知」。代码变化或快照不可还原时禁用无法验证的代码定位。
- 窄窗口下 Git 自动收起分支栏，保留提交列表和详情；分支入口仍可从顶栏访问。

## Usage

```sh
go run . [<commit> | <branch> | <pull request>] [<path>]
```

- `godiff` reviews the uncommitted changes of the repository you are in.
- `godiff HEAD~1` reviews a commit, against its first parent.
- `godiff main` compares the work tree, committed or not, with where it
  branched off `main`.
- `godiff a..b` / `godiff a...b` compares an arbitrary commit range.
- `godiff -w` opens in AI Walkthrough mode.
- `godiff --plan <file.md>` (or `godiff PLAN.md`) reviews a Markdown plan file.
- `godiff --pr 123`, `godiff pr 123`, `godiff owner/repo#123` or a GitHub PR URL
  reviews a GitHub pull request.
- `godiff --mr 23`, `godiff mr 23`, `godiff group/repo!23` or a GitLab MR URL
  reviews a GitLab merge request.
- `godiff --share [output.html]` exports a standalone HTML diff and exits.
- `godiff ../other-repo` opens another repository.

Every repository opens in a window of its own. **Godiff → Install Command Line
Tool…** installs a `godiff` command that opens the app on the repository it
runs in. Started from Finder or the Dock, the app reopens the repository opened
last, and **File → Open Recent** lists the ten opened lately.

### Keyboard

| Keys | |
|---|---|
| <kbd>⌘K</kbd> | Command bar |
| <kbd>⌘P</kbd> | Filter files |
| <kbd>⌘1</kbd> | Changes |
| <kbd>⌘2</kbd> | Git workspace |
| <kbd>⌘3</kbd> | Pull requests & merge requests |
| <kbd>⌘4</kbd> | Analysis history |
| <kbd>⌘⇧B</kbd> | Toggle the sidebar |
| <kbd>⌘,</kbd> | Settings |
| <kbd>⌘O</kbd> | Open a repository |
| <kbd>⌘⇧C</kbd> | Open a commit |
| <kbd>⇧/</kbd> | All the shortcuts |
| <kbd>⌘F</kbd> | Find in diffs |
| <kbd>⌘⇧F</kbd> | Search across files |
| <kbd>⌘S</kbd> | Save in-place edits |
| <kbd>F12</kbd> | Go to definition (also ⌘Click) |
| <kbd>J</kbd> | Next hunk |
| <kbd>K</kbd> | Previous hunk |
| <kbd>Enter</kbd> | Comment on the line under the cursor |
| <kbd>⌥Z</kbd> | Toggle word wrap |
| <kbd>⌘⇧O</kbd> | Open the file in your editor |
| <kbd>⌘R</kbd> | Refresh the changes |
| <kbd>⌘=</kbd> | Code font size up |
| <kbd>⌘-</kbd> | Code font size down |
| <kbd>⌘0</kbd> | Code font size reset |
| <kbd>⌘⇧I</kbd> | Review with AI |
| <kbd>⌘⇧W</kbd> | Toggle AI Walkthrough |
| <kbd>N</kbd> | Next review finding in the diff |
| <kbd>⇧N</kbd> | Previous review finding in the diff |
| <kbd>⌘⇧Enter</kbd> | Commit |
| <kbd>⌘⇧M</kbd> | Copy comments as Markdown |

Shortcuts can be remapped in the `keymap` object of the config file
(shortcut id to binding, e.g. `"command-bar": "Mod+Shift+p"`); changes
apply on restart. For shell completions: `godiff --completions zsh >
"${fpath[1]}/_godiff"` (bash and fish are supported too).

## Configuration

Settings live in `$GODIFF_CONFIG_DIR/godiff.jsonc`, `$XDG_CONFIG_HOME/godiff/godiff.jsonc`,
or `~/.godiff/godiff.jsonc` (**Godiff → Open Config File…**):

```jsonc
{
  "settings": {
    "codeFontFamily": "",          // e.g. "JetBrains Mono"; empty is SF Mono
    "codeFontSize": 13,
    "copyCommentsOnClose": false,
    "diffStyle": "split",          // or "unified"
    "diffSplitPercent": 0,         // 0 is 50/50
    "editorCommand": "",           // e.g. "zed {file}:{line}"
    "githubToken": "",             // empty uses the GitHub CLI's (gh auth login)
    "gitlabToken": "",             // empty uses $GITLAB_TOKEN / $GL_TOKEN / glab
    "aiAgent": "",                 // claude, codex, opencode or pi; empty is the first installed
    "aiModel": "",                 // e.g. "sonnet" or "deepseek/deepseek-flash"; empty is the agent's default
    "reviewCommentsPrefix": "# Address these Review Comments",
    "sidebarPosition": "left",     // or "right"
    "showWhitespace": false,
    "splitStagedUnstaged": false,  // separate Staged & Unstaged sections
    "markdownPreview": false,      // open Markdown files in Preview mode
    "theme": "system",             // or "light", "dark"
    "wordWrap": false
  }
}
```

Files open in `$GODIFF_EDITOR` or `editorCommand` (`{file}`, `{line}` and
`{repo}` are replaced), else VS Code, else the app the system opens them with.

Pull requests need no token to be read when they are public; to comment
and review, or to read private ones, sign in with the GitHub CLI (`gh auth
login`), or set `githubToken` or `$GH_TOKEN`.

## Development

```sh
go tool mygo dev          # the app, rebuilt as you edit
go test ./...             # including the views, run without a window
go tool mygo build        # Godiff.app and a disk image in build/
go run ./tools/genicon    # render resources/icon.svg to the app icon
go run ./tools/genfileicons <@pierre/trees package>  # update the file icons
```

`GODIFF_SNAPSHOTS=<dir> go test .` saves PNGs of the views the tests drive, and
`GODIFF_CAPTURE=<file.png>` makes the app save a picture of its window once
loaded, then quit. `GODIFF_DEBUG=1` logs every git command with its duration, the
frames that take more than 4ms to build, and whenever the main thread keeps
work waiting over 30ms. `GODIFF_NAME=<name>` runs a build apart from the
installed app, which would otherwise take its windows, and
`GODIFF_STARTUP_PROFILE=<file>` writes a CPU profile of the first seconds.

The code is in a few parts:

- `internal/git`: the repository through the `git` command: changes,
  history, commits, generated files, file contents (`git cat-file --batch`).
- `internal/diff`: parsing patches, and word-level differences.
- `internal/highlight`: syntax highlighting with Chroma.
- The `main` package: the window and its views (`view.go`, `sidebar.go`,
  `diffview.go`, `commit.go`, `palette.go`), the rows of the diff surface
  (`rows.go`), comments, find, settings and menus.

## Remaining differences from codiff

Cloud-hosted sharing (`codiff.dev`) is replaced by self-contained local HTML
export (`--share`), and Mermaid diagrams in Markdown render as syntax-highlighted
code blocks rather than SVG diagrams.
