package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (w *window) openAskAI(f *fileState) {
	w.askAIFile.Set(f)
	w.askAIQuestion.Set("")
	w.askAIAnswer.Set("")
	w.askAIErr.Set("")
	w.askAIOpen.Set(true)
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
	custom := strings.TrimSpace(w.settingsSnapshot().WalkthroughPrompt)
	if rules, _ := agent.LoadRepoRules(dir); rules != "" {
		if custom != "" {
			custom += "\n\n" + rules
		} else {
			custom = rules
		}
	}
	snippet := formatFilePatch(f)
	model := w.settingsSnapshot().AIModel

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		ans, err := agent.Ask(ctx, a, agent.AskRequest{
			Dir:          dir,
			Model:        model,
			Path:         f.Path,
			DiffSnippet:  snippet,
			Question:     q,
			CustomPrompt: custom,
		}, nil)
		w.postWork(func() {
			w.askAIBusy.Set(false)
			if err != nil {
				w.askAIErr.Set(err.Error())
				return
			}
			w.askAIAnswer.Set(ans)
		})
	}()
}

func (w *window) askAIDialog() {
	ui.Dialog(w.askAIOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(append(roostDialogPanelStyle(pal, 620), s.MaxHeight(540))...).Children(func() {
			roostDialogHeader(pal, iconSparkle, func() string {
				if f := w.askAIFile.Get(); f != nil {
					return w.t("diff.ask_ai") + " · " + f.Path
				}
				return w.t("diff.ask_ai")
			}, func() { w.askAIOpen.Set(false) })

			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				for _, key := range []string{"ask.preset_explain", "ask.preset_bugs", "ask.preset_refactor"} {
					p := w.t(key)
					ui.Button(p).OnClick(func() {
						w.askAIQuestion.Set(p)
						w.runAskAI(p)
					})
				}
			})

			submit := func() { w.runAskAI(w.askAIQuestion.Peek()) }
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(w.askAIQuestion).Placeholder(func() string { return w.t("ask.placeholder") }).
					OnSubmit(submit).AutoFocus().Style(s.Grow(1))
				ui.PrimaryButton(func() string {
					if w.askAIBusy.Get() {
						return w.t("ask.asking")
					}
					return w.t("ask.ask")
				}).Disabled(w.askAIBusy).OnClick(submit)
			})

			ui.Show(func() bool { return w.askAIErr.Get() != "" }, func() {
				ui.Box().Style(s.Padding(8, 10), s.Radius(6), s.Background(pal.delBg)).Children(func() {
					ui.Text(w.askAIErr).Style(s.FontSize(12), s.TextColor(pal.delText))
				})
			}, nil)

			ui.Show(w.askAIBusy, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(8)).Children(func() {
					ui.Spinner().Style(s.Width(16), s.Height(16))
					ui.Text(func() string { return w.t("ask.thinking") }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			}, nil)

			ui.Show(func() bool { return w.askAIAnswer.Get() != "" }, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(260)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), s.Padding(12), s.Radius(8),
						s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
						markdown.View(w.askAIAnswer, w.markdownOptions())
					})
				})
				ui.Row().Style(s.Justify(s.End)).Children(func() {
					ui.Button(func() string { return w.t("ask.copy_answer") }).OnClick(func() {
						if c := ui.Current(); c != nil {
							c.WriteClipboard(w.askAIAnswer.Peek())
							c.Toast("Copied AI answer")
						}
					})
				})
			}, nil)
		})
	})
}
