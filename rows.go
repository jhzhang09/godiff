package main

import (
	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/fileicon"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// side is the side of a diff a comment is on.
type side uint8

const (
	sideNew side = iota
	sideOld
)

// statusLetter is a file's status letter, as the file tree and the changed
// files card show it. Git marks untracked files "?", which reads as an
// error beside the A/M/D letters, and the diff shows them as additions.
func statusLetter(st diff.Status) string {
	if st == diff.Untracked {
		return "A"
	}
	return string(st)
}

// fileIcon draws the icon of a file's kind in its color.
func fileIcon(f *fileState, size float32) ui.Element {
	if f.Directory {
		return ui.Icon(iconFolder).Style(s.Width(size), s.Height(size), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	}
	if f.kind == nil {
		f.kind = fileicon.For(f.Path)
	}
	if f.kind == nil || f.kind.SVG == nil {
		return ui.Icon(iconFile).Style(s.Width(size), s.Height(size), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	}
	return ui.Icon(f.kind.SVG).Style(
		s.Width(size), s.Height(size),
		s.NoShrink(true),
		s.TextColor(s.LightDark(f.kind.Color(false), f.kind.Color(true))),
	)
}

func (w *window) hasContent(f *fileState) bool {
	return len(f.Hunks) > 0 || f.Binary || f.Directory || f.TooLarge || f.Note != "" ||
		f.Status != diff.Modified || f.OldPath != f.Path || f.ModeChange != ""
}

func (w *window) fileNote(f *fileState) string {
	switch {
	case f.Note != "":
		return f.Note
	case f.Binary:
		return "Binary file changed."
	case f.TooLarge:
		return "File is too large, so Godiff skipped rendering it."
	case len(f.Hunks) == 0 && f.OldPath != f.Path:
		return "File renamed without changes."
	case len(f.Hunks) == 0 && f.ModeChange != "":
		return "File mode changed: " + f.ModeChange + "."
	case len(f.Hunks) == 0 && f.Status == diff.Added, len(f.Hunks) == 0 && f.Status == diff.Untracked:
		return "Empty file added."
	case len(f.Hunks) == 0 && f.Status == diff.Deleted:
		return "Empty file deleted."
	case len(f.Hunks) == 0:
		return "No changes to show."
	}
	return ""
}
