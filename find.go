package main

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type findMatch struct {
	file int
	line int // 1-based line number
}

func (w *window) findBar() {
	matches := ui.NewMemoFunc(func() []findMatch {
		if !w.finding.Get() {
			return nil
		}
		q := strings.ToLower(strings.TrimSpace(w.query.Get()))
		if q == "" {
			return nil
		}
		files := w.filesSig.Get()
		var out []findMatch
		for fi, f := range files {
			if !w.hasContent(f) {
				continue
			}
			if strings.Contains(strings.ToLower(f.Path), q) {
				out = append(out, findMatch{file: fi, line: 1})
			}
			for _, h := range f.Hunks {
				for _, l := range h.Lines {
					if strings.Contains(strings.ToLower(l.Text), q) {
						ln := l.New
						if ln == 0 {
							ln = l.Old
						}
						out = append(out, findMatch{file: fi, line: ln})
					}
				}
			}
		}
		return out
	}, nil)

	ui.Effect(func() {
		ms := matches.Get()
		idx := w.matchIdx.Get()
		q := w.query.Get()
		open := w.finding.Get()
		ui.Untrack(func() struct{} {
			for _, f := range w.files {
				if f.diffState != nil {
					if open {
						f.diffState.SetFindQuery(editor.FindQuery{Text: q})
					} else {
						f.diffState.SetFindQuery(editor.FindQuery{})
					}
				}
			}
			if open && idx >= 0 && idx < len(ms) {
				m := ms[idx]
				if m.file >= 0 && m.file < len(w.files) {
					w.jumpToFileLine(w.files[m.file].Path, m.line)
				}
			}
			return struct{}{}
		})
	})

	ui.Box().Style(s.Padding(0, 12)).Children(func() {
		ui.FindBar(w.finding, w.query, func() int { return len(matches.Get()) }, w.matchIdx)
	})
}
