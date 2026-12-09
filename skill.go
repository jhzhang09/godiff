package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

const agentSkillContent = `---
name: godiff
description: Review local Git changes, commit ranges, pull/merge requests, implementation plans, or generate AI walkthroughs and shareable HTML diffs with Godiff.
---

# Godiff

Use ` + "`godiff`" + ` to review code changes, plans, and pull/merge requests natively:

- ` + "`godiff`" + ` — review uncommitted changes (staged, unstaged, untracked) in the current repository
- ` + "`godiff <branch>`" + ` — compare the working tree against ` + "`<branch>`" + `
- ` + "`godiff <commit>`" + ` — review a specific commit
- ` + "`godiff a..b`" + ` / ` + "`godiff a...b`" + ` — compare an arbitrary commit range
- ` + "`godiff -w`" + ` — open in AI Walkthrough mode (step-by-step narrative tour)
- ` + "`godiff --plan <file.md>`" + ` — review a Markdown implementation plan with inline comments
- ` + "`godiff --pr <number>`" + ` / ` + "`godiff pr <number>`" + ` — review a GitHub Pull Request
- ` + "`godiff --mr <number>`" + ` / ` + "`godiff mr <number>`" + ` — review a GitLab Merge Request
- ` + "`godiff --share [output.html]`" + ` — export a standalone, self-contained HTML diff/walkthrough
- ` + "`godiff --walkthrough-guide`" + ` — print the guide for authoring a walkthrough yourself, with this session's context: write the JSON it describes to a temporary file, then ` + "`godiff --walkthrough-file <path>`" + ` (add ` + "`--walkthrough-session <id>`" + ` with your session id when known)
`

type skillTarget struct {
	root string // agent config dir relative to home
	rel  string // skill file path relative to home
}

var skillTargets = []skillTarget{
	{root: ".claude", rel: filepath.Join(".claude", "skills", "godiff", "SKILL.md")},
	{root: ".codex", rel: filepath.Join(".codex", "skills", "godiff", "SKILL.md")},
	{root: filepath.Join(".config", "opencode"), rel: filepath.Join(".config", "opencode", "skills", "godiff", "SKILL.md")},
	{root: filepath.Join(".pi", "agent"), rel: filepath.Join(".pi", "agent", "skills", "godiff", "SKILL.md")},
	{root: filepath.Join(".gemini", "config"), rel: filepath.Join(".gemini", "config", "skills", "godiff", "SKILL.md")},
}

// installAgentSkillIn writes godiff/SKILL.md into every installed agent's
// skills directory under home (or into ~/.claude/skills if none exist yet).
func installAgentSkillIn(home string) ([]string, error) {
	var targets []string
	for _, t := range skillTargets {
		if fi, err := os.Stat(filepath.Join(home, t.root)); err == nil && fi.IsDir() {
			targets = append(targets, filepath.Join(home, t.rel))
		}
	}
	if len(targets) == 0 {
		targets = append(targets, filepath.Join(home, skillTargets[0].rel))
	}
	var installed []string
	for _, dst := range targets {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return installed, err
		}
		if err := os.WriteFile(dst, []byte(agentSkillContent), 0o644); err != nil {
			return installed, err
		}
		installed = append(installed, dst)
	}
	return installed, nil
}

func installAgentSkill() {
	go func() {
		home, err := os.UserHomeDir()
		if err != nil {
			mygo.Dialog.Error(tr(cfg.Get(), "dialog.install_skill_failed"), err.Error())
			return
		}
		paths, err := installAgentSkillIn(home)
		if err != nil {
			mygo.Dialog.Error(tr(cfg.Get(), "dialog.install_skill_failed"), err.Error())
			return
		}
		mygo.Dialog.Message(mygo.MessageOptions{
			Type:    mygo.MessageInfo,
			Message: tr(cfg.Get(), "dialog.skill_installed"),
			Detail:  trf(cfg.Get(), "dialog.skill_installed_to", strings.Join(paths, "\n")),
		})
	}()
}
