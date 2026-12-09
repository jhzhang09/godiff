package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type askAITurn struct {
	Question string
	Answer   string
	Agent    string
	Model    string
}

func (w *window) openAskAI(f *fileState) {
	w.askAIFile.Set(f)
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
	f := w.askAIFile.Peek()
	if f != nil && w.askAIHistory != nil {
		delete(w.askAIHistory, f.Path)
	}
	w.askAIAnswer.Set("")
	w.askAIErr.Set("")
	if w.askAITick != nil {
		w.askAITick.Update(func(n int) int { return n + 1 })
	}
}

func (w *window) runAskAI(question string) {
	f := w.askAIFile.Peek()
	q := strings.TrimSpace(question)
	if f == nil || q == "" || w.askAIBusy.Peek() {
		return
	}
	a, ok := w.chosenAgent()
	if !ok {
		w.askAIErr.Set("No AI agent installed (install claude, codex, opencode, pi, or agy)")
		return
	}
	w.askAIBusy.Set(true)
	w.askAIErr.Set("")
	w.askAIAnswer.Set("")

	dir := ""
	if w.repo != nil {
		dir = w.repo.Root
	}
	custom, _ := agent.LoadRepoRules(dir)
	snippet := formatFilePatch(f)
	model := w.settingsSnapshot().ModelFor(a.Name)

	// Include recent conversation turns for follow-up context.
	promptQ := q
	if w.askAIHistory != nil {
		if turns := w.askAIHistory[f.Path]; len(turns) > 0 {
			var hist strings.Builder
			hist.WriteString("Previous conversation about this file:\n")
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
	path := f.Path

	go func() {
		defer cancel()
		ans, err := agent.Ask(ctx, a, agent.AskRequest{
			Dir:          dir,
			Model:        model,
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
			w.askAIHistory[path] = append(w.askAIHistory[path], askAITurn{
				Question: q,
				Answer:   ans,
				Agent:    a.Label,
				Model:    model,
			})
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
				if f := w.askAIFile.Get(); f != nil {
					return w.t("diff.ask_ai") + " · " + f.Path
				}
				return w.t("diff.ask_ai")
			}, func() { w.askAIOpen.Set(false) })

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				w.agentMenu()
				w.modelMenu()
				ui.Box().Style(s.Grow(1))
				ui.Dynamic(func() {
					_ = w.askAITick.Get()
					f := w.askAIFile.Get()
					if f != nil && w.askAIHistory != nil && len(w.askAIHistory[f.Path]) > 0 {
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
				f := w.askAIFile.Get()
				var turns []askAITurn
				if f != nil && w.askAIHistory != nil {
					turns = w.askAIHistory[f.Path]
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
											ui.Text(tItem.Agent).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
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
