# Godiff

English | [简体中文](README.zh-CN.md)

**Review changes where they happen — in a fast native window, with your coding
agent beside you.**

Godiff is a local Git diff reviewer and committer for the desktop, written in
Go on top of [MyGo](https://mygo.egoist.dev/)'s native UI — no webview, no
JavaScript. It is a reimplementation of [codiff](https://github.com/nkzw-tech/codiff)
that keeps codiff's review core and extends it with in-place editing, a full Git
workflow, and an AI studio built around the agent CLIs already on your machine
(Claude Code, Codex, OpenCode, Pi, Antigravity).

![Godiff reviewing uncommitted changes in split diff view](docs/screenshots/app-dark.png)

## Highlights

- **Native and instant.** One GPU-drawn window per repository, system fonts,
  menus, dark mode and vibrancy. Diff rendering, syntax highlighting and
  word-level marks are all local; nothing is uploaded anywhere.
- **Review, edit, commit — without leaving the diff.** Working-tree files can
  be edited in place, staged and unstaged per file or hunk, and committed
  selectively. Other staged work stays staged.
- **Comments that go somewhere.** Click a line, write, and copy every comment
  as Markdown with its diff context — for an agent or a colleague. On GitHub
  PRs and GitLab MRs the same comments submit as a real review.
- **An AI studio, not a button.** Structured AI reviews with navigable
  findings, step-by-step walkthroughs, per-file Ask AI, and AI Fix — which
  turns findings into verified changes in your working tree. Every run is a
  saved session you can reopen from history.
- **A Git client where you need one.** Branches, tags, stashes, reflog,
  cherry-pick, revert, rebase, merge — plus fetch/pull/push with ahead/behind
  state, all next to the diff they affect.
- **Bilingual and yours.** Complete English/简体中文 interface, themes
  included (bundled Licht/Dunkel, presets, and your own Zed theme files),
  and shortcuts you can remap.

## Features

### Reviewing changes

- Staged, unstaged and untracked files against `HEAD` in one scrolling
  surface of file cards with sticky headers and a minimap; or separate
  **Staged** / **Unstaged** sections when you split them.
- Split and unified diffs with syntax highlighting, word-level change marks,
  unchanged-line expansion, image diffs, and Markdown preview with native
  Mermaid diagram rendering (zoomable with source toggle).
- Files can be **edited in place** in the working-tree diff and saved with
  ⌘S; per-file, per-hunk, and **per-line** stage/unstage/discard; per-block
  and whole-file merge conflict resolution; committing selected files with
  Amend, `--signoff`, `--no-verify`, and AI-drafted commit messages.
- **File history & Git Blame**: inspect any file's commit history or line-by-line
  blame directly from the file menu and jump to any commit.
- **Viewed** tracking: marking a file viewed collapses it until it changes
  again. Generated files (lockfiles, `*.min.js`, `linguist-generated`, …)
  and dependency folders start collapsed; noisy files can be skipped in AI
  runs.
- Lightweight definition lookup: <kbd>F12</kbd> or ⌘Click on an identifier
  jumps to likely local definitions — no language server.
- Find in diffs (⌘F), cross-file search & replace (⌘⇧F, with case-sensitive,
  regex, and diff-hunk vs full-file scopes), file filter (⌘P), and a
  command bar (⌘K) for everything else.
- When the work tree changes on disk (an editor saving, an external commit),
  Godiff does not clobber you: ordinary changes raise a dismissible banner
  listing what changed, reloading merges incrementally and preserves your
  reading state, unsaved edits are never overwritten, and an external `HEAD`
  move reloads only when nothing is dirty. Polling backs off while the
  window is unfocused and checks immediately on refocus.
- The file tree groups by directory, kind, or AI note, with per-file status,
  counts, viewed marks and dirty indicators; generated-file groups are
  summarized in the sidebar footer.

### Git workspace

- History with a commit graph: filter by subject/author/SHA, select one or
  many commits (the combined diff updates live, order-independent), reword
  `HEAD`, squash contiguous top commits, compare against a branch, checkout
  tags (detached), and jump back to the working tree.
- Branches (local and remote), tags, stashes, and **Git worktrees** in one
  tree: create a branch from any commit, merge, cherry-pick, revert, rebase,
  rename, delete (force delete and remote deletion ask first), push tags,
  apply/pop/drop stashes, add/open/remove linked worktrees, and undo via
  reflog (`HEAD@{1}` mixed reset).
- Fetch / pull / push from the branch card with ahead/behind counts; pull
  strategy (merge or rebase) is configurable. Conflicts and in-progress
  operations surface as banners with continue/abort actions.

### Pull & merge requests

- Browse GitHub PRs and GitLab MRs (⌘3) with Open / Mine / Draft / Closed
  filters, create new PRs/MRs (with AI-drafted titles and descriptions),
  checkout PR/MR branches locally, or open by number (`--pr 123`),
  `owner/repo#123`, or full URL. Commits are fetched locally so a PR reads
  like local changes.
- Inline review threads and discussions: reply, resolve, view CI checks and
  GitLab pipeline jobs, filter by commit, merge PRs/MRs, and submit a review
  — Comment, Approve, or Request changes — with **each action keeping its own
  draft summary** until submitted.

### AI review, walkthroughs and fixes

Godiff drives the agent CLIs you already have installed as local subprocesses;
nothing is sent anywhere else.

- **Review** (⌘⇧I): a structured review of the current scope — summary,
  grouped files, file notes and line findings. In the diff you can step
  through findings with the finding bar or <kbd>N</kbd> / <kbd>⇧N</kbd>;
  every finding links back to its exact location.
- **Walkthrough** (`-w`, ⌘⇧W): a narrative, step-by-step tour from entry
  point to details, generated by the agent. Steps keep their own read state;
  switching scopes never loses your place.
- **AI Fix**: turn AI review findings or **your own inline review comments**
  into fixes the agent applies in your working tree and verifies; the result
  is reported in the session.
- **Ask AI**: ask questions about a file, selected lines, or the entire diff
  scope, with persistent multi-turn conversation history.
- **Authored walkthroughs**: an agent already working in your repository can
  write the walkthrough itself, with its own conversation as context:
  `godiff --walkthrough-guide` prints the authoring guide and schema;
  `godiff --walkthrough-file <path>` opens the JSON it wrote as a saved
  session (`--walkthrough-session <id>` links the agent's session).
- **Sessions & history** (AI Studio, ⌘4): every review and walkthrough is
  saved per scope; regenerating keeps the old result readable until the new
  one lands. History groups by scope and is searchable by SHA, subject and
  summary, with a filter for multi-commit sets. Interrupted runs (failed,
  cancelled, app closed) keep their state.
- **Models & reasoning**: catalogs are discovered from the agent CLIs
  (Codex, OpenCode, Pi, Antigravity; Claude uses its model aliases). Model
  choices are stored **per agent**; reasoning effort can be pinned for
  Codex, Claude and Antigravity (Codex levels come from its catalog for the
  chosen model). If a chosen model is unavailable, the run retries once
  with the agent's default model and the stale choice is cleared.
- Plan review: `--plan <file.md>` opens a Markdown implementation plan as a
  reviewable, commentable document. **Godiff → Install Agent Skill…**
  installs the `godiff` skill for every detected agent (Claude Code, Codex,
  OpenCode, Pi, Antigravity).

### Sharing

- `--share [out.html]` (or **File → Export Shareable HTML…**) writes a
  single self-contained HTML file with the diff, comments, review and
  walkthrough — openable anywhere, no account, no network.
- Review comments copy as Markdown with diff context (`copyCommentsOnClose`
  can also print them when the window closes).

## Get started

From source (Go and the MyGo toolchain via `go tool`):

```sh
go run .                                  # review the repository you are in
go run . ~/work/my-project                # …or another one
go tool mygo dev                          # run with live reload while editing
go tool mygo build                        # Godiff.app + .dmg in build/
```

Or install the `godiff` command from the app (**Godiff → Install Command
Line Tool…**) and run it like any other CLI. Opening the app with no
repository shows a welcome window with your recent repositories.

## Usage

```text
godiff [<commit> | <branch> | <a..b> | <pr/mr> | <plan.md>] [<path>]
```

| Invocation | What it opens |
|---|---|
| `godiff` | Uncommitted changes of the current repository |
| `godiff HEAD~1` | A commit, against its first parent |
| `godiff main` | The work tree compared with where it branched off `main` |
| `godiff a..b` / `godiff a...b` | An arbitrary commit range |
| `godiff -w` | AI Walkthrough mode for the target |
| `godiff --commit <ref>` / `--branch <ref>` / `--range <a..b>` | Explicit forms of the above |
| `godiff --pr 123` (also `godiff pr 123`, `godiff owner/repo#123`, PR URL) | A GitHub pull request |
| `godiff --mr 23` (also `godiff mr 23`, `godiff group/repo!23`, MR URL) | A GitLab merge request |
| `godiff --plan <file.md>` (also `godiff PLAN.md`) | A Markdown plan file |
| `godiff --agent <name>` | Agent for AI features: `claude`, `codex`, `opencode`, `pi`, `agy` |
| `godiff --share [out.html]` | Export standalone HTML and exit |
| `godiff --walkthrough-guide` | Print the walkthrough authoring guide and exit |
| `godiff --walkthrough-file <path> [--walkthrough-session <id>]` | Open an agent-authored walkthrough |
| `godiff --completions <bash\|fish\|zsh>` | Print shell completions and exit |
| `godiff --cwd <dir>` | Directory relative paths resolve from |
| `godiff <path>` | Another repository (each opens in its own window) |

Shell completions complete flags, agent names and — inside a repository —
branch names, tags and recent commits:

```sh
godiff --completions zsh > "${fpath[1]}/_godiff"          # zsh
godiff --completions bash > ~/.local/share/bash-completion/completions/godiff
godiff --completions fish > ~/.config/fish/completions/godiff.fish
```

### Keyboard

| Keys | |
|---|---|
| <kbd>⌘K</kbd> | Command bar |
| <kbd>⌘P</kbd> | Filter files |
| <kbd>⌘1</kbd> | Changes |
| <kbd>⌘2</kbd> | Git workspace |
| <kbd>⌘3</kbd> | Pull requests & merge requests |
| <kbd>⌘4</kbd> | AI Studio |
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

The shortcuts panel (⇧/) is searchable and always in step with the bindings
below.

## Configuration

Settings live in `$GODIFF_CONFIG_DIR/godiff.jsonc`,
`$XDG_CONFIG_HOME/godiff/godiff.jsonc`, or `~/.godiff/godiff.jsonc`
(**Godiff → Open Config File…**). The file is JSONC (comments and trailing
commas allowed) and changes apply as you edit, except where noted.

| Field | Default | Description |
|---|---|---|
| `codeFontFamily` | `""` | Code font family name; empty is the system mono stack |
| `codeFontSize` | `13` | Code font size, 10–32 |
| `copyCommentsOnClose` | `false` | Copy comments as Markdown when the window closes |
| `diffStyle` | `"split"` | `"split"` or `"unified"` |
| `diffSplitPercent` | `0` | Split position percent; 0 is 50/50 |
| `editorCommand` | `""` | `{file}`, `{line}`, `{repo}` are replaced |
| `githubToken` | `""` | Empty uses `gh auth login`, then `$GH_TOKEN` / `$GODIFF_GITHUB_TOKEN` |
| `gitlabToken` | `""` | Empty uses `$GITLAB_TOKEN` / `$GL_TOKEN` or `glab` |
| `gitlabTokens` | `{}` | Per-host GitLab tokens (host → token) |
| `aiAgent` | `""` | `claude`, `codex`, `opencode`, `pi`, `agy`; empty is the first installed |
| `aiModel` | `""` | Shared fallback model; empty is the agent's default |
| `claudeModel` / `codexModel` / `openCodeModel` / `piModel` / `agyModel` | `""` | Per-agent model; overrides `aiModel` when set |
| `codexReasoningEffort` | `""` | `low`, `medium`, `high`, `xhigh`, `max`, `ultra` (per catalog) |
| `claudeReasoningEffort` | `""` | `low`, `medium`, `high`, `xhigh`, `max` |
| `agyReasoningEffort` | `""` | `none`, `low`, `medium`, `high`, `xhigh`, `max` |
| `walkthroughPrompt` | `""` | Extra instructions for walkthrough generation |
| `reviewCommentsPrefix` | `"# Address these Review Comments"` | Header of copied comments |
| `sidebarPosition` | `"left"` | `"left"` or `"right"` |
| `showWhitespace` | `false` | Show whitespace-only changes in diffs and counts |
| `ignoreWhitespace` | `false` | Ignore whitespace in diffs |
| `expandUnchanged` | `false` | Show full files instead of collapsing unchanged lines |
| `splitStagedUnstaged` | `false` | Separate Staged & Unstaged sections |
| `markdownPreview` | `false` | Open Markdown files in Preview mode by default |
| `markdownOpenAsDiff` | `false` | Open Markdown as diff even in Preview-capable views |
| `skipNoiseFiles` | `true` | Skip lockfiles/generated files in AI runs |
| `hideEditHint` | `false` | The in-place editing tip was dismissed (internal) |
| `pullRebase` | `false` | Pull by rebasing instead of merging |
| `theme` | `"system"` | `"system"`, `"light"` or `"dark"` |
| `codeTheme` | `""` | Built-in name (`github`, `catppuccin`, `tokyo-night`), a Zed theme path, or `{"light": "…", "dark": "…"}` |
| `wordWrap` | `false` | Wrap long diff lines |
| `language` | `""` | `""` (system), `"en"` or `"zh-CN"` |

Files open in `$GODIFF_EDITOR` or `editorCommand` (with `{file}`, `{line}`
and `{repo}` replaced), else VS Code, else the app the system chooses.
Public PRs need no token to read; commenting, reviewing private ones, or
GitLab instances need the tokens above.

### Key bindings

Every shortcut can be remapped in a top-level `keymap` object — shortcut id
to binding, modifiers first (`Mod`, `Ctrl`, `Alt`, `Shift`), key last:

```jsonc
{
  "keymap": {
    "command-bar": "Mod+Shift+p",
    "find": "Mod+g"
  }
}
```

Ids are the registry's (`command-bar`, `filter`, `tab-files`, `tab-git`,
`tab-pulls`, `tab-ai`, `toggle-sidebar`, `settings`, `open-folder`,
`open-commit`, `shortcuts`, `find`, `global-search`, `save`, `def`,
`next-hunk`, `prev-hunk`, `add-comment`, `toggle-wrap`, `open-editor`,
`refresh`, `font-up`, `font-down`, `font-reset`, `ai-review`,
`ai-walkthrough`, `next-note`, `prev-note`, `commit`, `copy-comments`).
Keys may be letters, digits, punctuation, `F1`–`F12`, or names like `Enter`,
`Escape`, `Space`, `ArrowUp`. An unparseable binding, or one colliding with
an earlier shortcut, keeps the default. Changes apply on restart; the
shortcuts panel and menus always show the effective bindings.

## AI agents

Godiff runs the agent CLIs found on your `PATH` (and their usual install
locations) as local subprocesses. Selection order: `--agent`, then
`aiAgent`, then the first installed of Claude Code, Codex, OpenCode, Pi,
Antigravity.

| Agent | Models | Reasoning effort |
|---|---|---|
| Claude Code (`claude`) | `fable`, `opus`, `sonnet`, `haiku` aliases | `--effort` levels |
| Codex (`codex`) | Discovered from `codex debug models` | `model_reasoning_effort` per catalog |
| OpenCode (`opencode`) | `opencode models`, config and recent-model state | Variant from OpenCode's own state |
| Pi (`pi`) | `pi --list-models` | Agent default |
| Antigravity (`agy`) | `agy models` | `--effort` levels |

Sign in to each CLI once (`claude`, `codex`, …) before first use. Nothing
godiff sends leaves the machine except through the agent CLI you choose and
the GitHub/GitLab APIs for PR/MR work.

## Development

```sh
go tool mygo dev          # the app, rebuilt as you edit
go test ./...             # including the views, run without a window
go tool mygo build        # Godiff.app and a disk image in build/
go run ./tools/genicon    # render resources/icon.svg to the app icon
go run ./tools/genfileicons <@pierre/trees package>  # update the file icons
```

Environment knobs: `GODIFF_CONFIG_DIR` (config/state directory),
`GODIFF_EDITOR`, `GODIFF_CAPTURE=<png>` (save a window picture after load,
then quit; add `GODIFF_CAPTURE_SETUP=commit|history|palette|find|pulls|ai|settings|shortcuts|refresh`
to pose first), `GODIFF_SNAPSHOTS=<dir>` (save view PNGs during tests),
`GODIFF_DEBUG=1` (log every git command with its duration, frames taking
over 4ms to build, and main-thread waits over 30ms), `GODIFF_NAME=<name>`
(run beside the installed app), `GODIFF_STARTUP_PROFILE=<file>` and
`GODIFF_CPUPROFILE=<file>` (CPU profiles).

The code is in a few parts:

- `internal/git`: the repository through the `git` command — changes,
  history, commits, generated files, file contents (`git cat-file
  --batch`), and the Git workflow operations.
- `internal/diff`: parsing patches, and word-level differences.
- `internal/highlight`: syntax highlighting with Chroma.
- `internal/agent`: the coding-agent backends (review, walkthrough, fix,
  ask, commit messages) and their model catalogs.
- `internal/share`: the standalone HTML export.
- The `main` package: the window and its views (`view.go`, `sidebar.go`,
  `diffview.go`, `commit.go`, `palette.go`, `git_workflow.go` and friends),
  the rows of the diff surface (`rows.go`), comments, find, settings,
  menus, shortcuts and completions.

## Remaining differences from codiff

Godiff covers Codiff's desktop review surface and adds in-place editing, AI
Fix, and a full Git workflow. What it deliberately does not do:

- No terminal UI (`codiff --tui`): Godiff is a desktop app; its command
  opens windows.
- No cloud-hosted sharing (`codiff.dev`, `codiff --share` upload): sharing
  is a self-contained local HTML file (`--share`), with no account or
  network.
- No Rex integration.
