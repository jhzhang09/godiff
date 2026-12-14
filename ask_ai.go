package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type askAITurn struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Agent    string `json:"agent,omitempty"`
	Model    string `json:"model,omitempty"`
}

func askHistoryPath(repoRoot string) string {
	if repoRoot == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(repoRoot))
	return filepath.Join(configDir(), "ask_history", hex.EncodeToString(sum[:8])+".json")
}

func (w *window) ensureAskAIHistoryLoaded() {
	if w.askAIHistoryLoaded || w.repo == nil {
		return
	}
	w.askAIHistoryLoaded = true
	p := askHistoryPath(w.repo.Root)
	if p == "" {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var loaded map[string][]askAITurn
	if json.Unmarshal(data, &loaded) == nil && loaded != nil {
		if w.askAIHistory == nil {
			w.askAIHistory = loaded
		} else {
			for k, v := range loaded {
				if len(w.askAIHistory[k]) == 0 {
					w.askAIHistory[k] = v
				}
			}
		}
	}
}

func (w *window) saveAskAIHistory() {
	if w.repo == nil || w.askAIHistory == nil {
		return
	}
	p := askHistoryPath(w.repo.Root)
	if p == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(w.askAIHistory, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(p, data, 0o600)
}

func (w *window) currentAskKey() string {
	if w.askAIKey != nil {
		if k := w.askAIKey.Peek(); k != "" {
			return k
		}
	}
	if f := w.askAIFile.Peek(); f != nil {
		return f.Path
	}
	return ""
}

func (w *window) openAskAI(f *fileState) {
	w.ensureAskAIHistoryLoaded()
	w.askAIFile.Set(f)
	if w.askAISelection != nil {
		w.askAISelection.Set("")
	}
	if w.askAIScopeMode != nil {
		w.askAIScopeMode.Set(false)
	}
	if f != nil {
		if w.askAILabel != nil {
			w.askAILabel.Set(f.Path)
		}
		if w.askAIKey != nil {
			w.askAIKey.Set(f.Path)
		}
	}
	w.askAIQuestion.Set("")
	w.askAIAnswer.Set("")
	w.askAIErr.Set("")
	w.askAIOpen.Set(true)
	if w.askAITick != nil {
		w.askAITick.Update(func(n int) int { return n + 1 })
	}
}

func (w *window) openAskAISelection(f *fileState, sd side, startLine, endLine int) {
	if f == nil {
		return
	}
	w.ensureAskAIHistoryLoaded()
	lo, hi := min(startLine, endLine), max(startLine, endLine)
	lines := f.newLines
	sideTag := "new"
	if sd == sideOld {
		lines = f.oldLines
		sideTag = "old"
	}
	var snippet strings.Builder
	fmt.Fprintf(&snippet, "# Selected lines %d-%d (%s) in %s\n", lo, hi, sideTag, f.Path)
	for ln := max(1, lo); ln <= min(len(lines), hi); ln++ {
		fmt.Fprintf(&snippet, "%d: %s\n", ln, lines[ln-1])
	}
	w.askAIFile.Set(f)
	if w.askAIScopeMode != nil {
		w.askAIScopeMode.Set(false)
	}
	if w.askAISelection != nil {
		w.askAISelection.Set(snippet.String())
	}
	lbl := fmt.Sprintf("%s:L%d", f.Path, lo)
	if hi != lo {
		lbl = fmt.Sprintf("%s:L%d-%d", f.Path, lo, hi)
	}
	if w.askAILabel != nil {
		w.askAILabel.Set(lbl)
	}
	if w.askAIKey != nil {
		w.askAIKey.Set(f.Path)
	}
	w.askAIQuestion.Set("")
	w.askAIAnswer.Set("")
	w.askAIErr.Set("")
	w.askAIOpen.Set(true)
	if w.askAITick != nil {
		w.askAITick.Update(func(n int) int { return n + 1 })
	}
}

func (w *window) openAskAIScope() {
	w.ensureAskAIHistoryLoaded()
	w.askAIFile.Set(nil)
	if w.askAIScopeMode != nil {
		w.askAIScopeMode.Set(true)
	}
	if w.askAISelection != nil {
		w.askAISelection.Set("")
	}
	lbl := w.sourceScopeLabel(w.source)
	if lbl == "" {
		lbl = w.tPeek("ask.whole_diff")
	}
	if w.askAILabel != nil {
		w.askAILabel.Set(lbl)
	}
	if w.askAIKey != nil {
		w.askAIKey.Set("scope:" + analysisKey("", w.source))
	}
	w.askAIQuestion.Set("")
	w.askAIAnswer.Set("")
	w.askAIErr.Set("")
	w.askAIOpen.Set(true)
	if w.askAITick != nil {
		w.askAITick.Update(func(n int) int { return n + 1 })
	}
}

func (w *window) stopAskAI() {
	w.askAIGen++
	if w.askAICancel != nil {
		w.askAICancel()
		w.askAICancel = nil
	}
	w.askAIBusy.Set(false)
}

func (w *window) clearAskAIHistory() {
	key := w.currentAskKey()
	if key != "" && w.askAIHistory != nil {
		delete(w.askAIHistory, key)
		w.saveAskAIHistory()
	}
	w.askAIAnswer.Set("")
	w.askAIErr.Set("")
	if w.askAITick != nil {
		w.askAITick.Update(func(n int) int { return n + 1 })
	}
}

func (w *window) buildAskContext() (path, snippet string, ok bool) {
	if w.askAIScopeMode != nil && w.askAIScopeMode.Peek() {
		files := w.filesSig.Peek()
		var reqFiles []agent.File
		for _, f := range files {
			if f.Directory || f.Binary {
				continue
			}
			reqFiles = append(reqFiles, agent.File{Path: f.Path, Patch: formatFilePatch(f)})
		}
		inc, _ := agent.FilterFilesForAI(reqFiles, w.settingsSnapshot().SkipNoiseFiles)
		if len(inc) == 0 {
			inc = reqFiles
		}
		var b strings.Builder
		const maxLen = 120_000
		for _, f := range inc {
			if b.Len()+len(f.Patch) > maxLen && b.Len() > 0 {
				fmt.Fprintf(&b, "\n... (remaining files truncated)\n")
				break
			}
			fmt.Fprintf(&b, "=== %s ===\n%s\n\n", f.Path, f.Patch)
		}
		lbl := w.sourceScopeLabel(w.source)
		if lbl == "" {
			lbl = "current diff"
		}
		return lbl, b.String(), b.Len() > 0
	}
	f := w.askAIFile.Peek()
	if f == nil {
		return "", "", false
	}
	patch := formatFilePatch(f)
	if w.askAISelection != nil {
		if sel := strings.TrimSpace(w.askAISelection.Peek()); sel != "" {
			patch = sel + "\n\nFull file diff:\n" + patch
		}
	}
	return f.Path, patch, true
}

func (w *window) runAskAI(question string) {
	q := strings.TrimSpace(question)
	if q == "" || w.askAIBusy.Peek() {
		return
	}
	path, snippet, ok := w.buildAskContext()
	if !ok {
		return
	}
	a, ok := w.chosenAgent()
	if !ok {
		w.askAIErr.Set("No AI agent installed (install claude, codex, opencode, pi, or agy)")
		return
	}
	w.ensureAskAIHistoryLoaded()
	w.askAIBusy.Set(true)
	w.askAIErr.Set("")
	w.askAIAnswer.Set("")

	dir := ""
	if w.repo != nil {
		dir = w.repo.Root
	}
	custom, _ := agent.LoadRepoRules(dir)
	model := w.effectiveModel(a)
	reasoning := w.effectiveReasoning(a)
	histKey := w.currentAskKey()
	if histKey == "" {
		histKey = path
	}

	// Include recent conversation turns for follow-up context.
	promptQ := q
	if w.askAIHistory != nil {
		if turns := w.askAIHistory[histKey]; len(turns) > 0 {
			var hist strings.Builder
			hist.WriteString("Previous conversation about this target:\n")
			start := max(0, len(turns)-4)
			for _, t := range turns[start:] {
				fmt.Fprintf(&hist, "User: %s\nAssistant: %s\n\n", t.Question, t.Answer)
			}
			hist.WriteString("Follow-up question: ")
			hist.WriteString(q)
			promptQ = hist.String()
		}
	}

	w.askAIGen++
	gen := w.askAIGen
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	w.askAICancel = cancel

	go func() {
		defer cancel()
		ans, err := agent.Ask(ctx, a, agent.AskRequest{
			Dir:          dir,
			Model:        model,
			Reasoning:    reasoning,
			Path:         path,
			DiffSnippet:  snippet,
			Question:     promptQ,
			CustomPrompt: custom,
		}, nil)
		w.postWork(func() {
			if gen != w.askAIGen {
				return
			}
			w.askAIBusy.Set(false)
			w.askAICancel = nil
			if err != nil {
				if ctx.Err() == nil {
					w.askAIErr.Set(err.Error())
				}
				return
			}
			if w.askAIHistory == nil {
				w.askAIHistory = map[string][]askAITurn{}
			}
			w.askAIHistory[histKey] = append(w.askAIHistory[histKey], askAITurn{
				Question: q,
				Answer:   ans,
				Agent:    a.Label,
				Model:    model,
			})
			w.saveAskAIHistory()
			w.askAIAnswer.Set(ans)
			w.askAIQuestion.Set("")
			if w.askAITick != nil {
				w.askAITick.Update(func(n int) int { return n + 1 })
			}
		})
	}()
}

func (w *window) askAIDialog() {
	ui.Dialog(w.askAIOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(append(roostDialogPanelStyle(pal, 660), s.MaxHeight(600))...).Children(func() {
			roostDialogHeader(pal, iconSparkle, func() string {
				if w.askAILabel != nil {
					if lbl := w.askAILabel.Get(); lbl != "" {
						return w.t("diff.ask_ai") + " · " + lbl
					}
				}
				if f := w.askAIFile.Get(); f != nil {
					return w.t("diff.ask_ai") + " · " + f.Path
				}
				return w.t("diff.ask_ai")
			}, func() { w.askAIOpen.Set(false) })

			ui.Dynamic(func() {
				_ = w.settingsSig.Get()
				_ = w.aiTick.Get()
				_ = w.askAITick.Get()
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					w.agentMenu()
					w.modelMenu()
					ui.Box().Style(s.Grow(1))
					key := w.currentAskKey()
					if key != "" && w.askAIHistory != nil && len(w.askAIHistory[key]) > 0 {
						ui.Button(w.t("ask.clear_chat")).OnClick(w.clearAskAIHistory)
					}
				})
			})

			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				for _, key := range []string{"ask.preset_explain", "ask.preset_bugs", "ask.preset_refactor"} {
					p := w.t(key)
					ui.Button(p).Disabled(w.askAIBusy).OnClick(func() {
						w.askAIQuestion.Set(p)
						w.runAskAI(p)
					})
				}
			})

			submit := func() { w.runAskAI(w.askAIQuestion.Peek()) }
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(w.askAIQuestion).Placeholder(func() string { return w.t("ask.placeholder") }).
					OnSubmit(submit).AutoFocus().Style(s.Grow(1))
				ui.Show(w.askAIBusy, func() {
					ui.Button(w.t("wt.stop")).OnClick(w.stopAskAI)
				}, func() {
					ui.PrimaryButton(func() string { return w.t("ask.ask") }).OnClick(submit)
				})
			})

			ui.Show(func() bool { return w.askAIErr.Get() != "" }, func() {
				ui.Box().Style(s.Padding(8, 10), s.Radius(radiusSm), s.Background(pal.delBg)).Children(func() {
					ui.Text(w.askAIErr).Style(s.FontSize(fontBody), s.TextColor(pal.delText))
				})
			}, nil)

			ui.Show(w.askAIBusy, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(8)).Children(func() {
					ui.Spinner().Style(s.Width(16), s.Height(16))
					ui.Text(func() string { return w.t("ask.thinking") }).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
				})
			}, nil)

			ui.Dynamic(func() {
				_ = w.askAITick.Get()
				key := w.currentAskKey()
				var turns []askAITurn
				if key != "" && w.askAIHistory != nil {
					turns = w.askAIHistory[key]
				}
				if len(turns) == 0 {
					return
				}
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(280)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.PaddingRight(6)).Children(func() {
						for _, turn := range turns {
							tItem := turn
							ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
								ui.Row().Style(s.Padding(7, 10), s.Radius(radiusMd), s.Background(pal.pill), s.Align(s.Center)).Children(func() {
									ui.Text(tItem.Question).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.Grow(1))
								})
								ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Radius(radiusMd), s.Gap(6),
									s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
									markdown.View(tItem.Answer, w.markdownOptions())
									ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
										if tItem.Agent != "" {
											lbl := tItem.Agent
											if tItem.Model != "" {
												lbl += " · " + tItem.Model
											}
											ui.Text(lbl).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
										}
										ui.Box().Style(s.Grow(1))
										ui.Button(w.t("ask.copy_answer")).OnClick(func() {
											if c := ui.Current(); c != nil {
												c.WriteClipboard(tItem.Answer)
												c.Toast("Copied AI answer")
											}
										})
									})
								})
							})
						}
					})
				})
			})
		})
	})
}
