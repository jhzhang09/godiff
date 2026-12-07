// Package zedtheme parses Zed theme JSON files for syntax and diff colors.
package zedtheme

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Theme holds parsed colors from a Zed theme variant.
type Theme struct {
	Name       string
	Appearance string // "light" or "dark"
	Background string
	Text       string
	LineNumber string
	Added      string
	Deleted    string
	Syntax     map[string]string
}

type zedThemeFile struct {
	Themes []struct {
		Name       string `json:"name"`
		Appearance string `json:"appearance"`
		Style      struct {
			Background            string `json:"background"`
			EditorBackground      string `json:"editor.background"`
			Text                  string `json:"text"`
			EditorForeground      string `json:"editor.foreground"`
			LineNumber            string `json:"editor.line_number"`
			VersionControlAdded   string `json:"version_control.added"`
			VersionControlDeleted string `json:"version_control.deleted"`
			Syntax                map[string]struct {
				Color string `json:"color"`
			} `json:"syntax"`
		} `json:"style"`
	} `json:"themes"`
}

// LoadFile reads a Zed theme JSON file and returns the variant matching wantAppearance ("light" or "dark").
func LoadFile(path, wantAppearance string) (*Theme, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data, wantAppearance)
}

// Parse parses Zed theme JSON bytes and selects the variant matching wantAppearance.
func Parse(data []byte, wantAppearance string) (*Theme, error) {
	var f zedThemeFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if len(f.Themes) == 0 {
		return nil, fmt.Errorf("no themes in Zed theme file")
	}
	chosen := &f.Themes[0]
	for i := range f.Themes {
		if strings.EqualFold(f.Themes[i].Appearance, wantAppearance) {
			chosen = &f.Themes[i]
			break
		}
	}
	st := chosen.Style
	bg := st.EditorBackground
	if bg == "" {
		bg = st.Background
	}
	txt := st.EditorForeground
	if txt == "" {
		txt = st.Text
	}
	syn := make(map[string]string, len(st.Syntax))
	for k, v := range st.Syntax {
		if v.Color != "" {
			syn[k] = v.Color
		}
	}
	return &Theme{
		Name:       chosen.Name,
		Appearance: strings.ToLower(chosen.Appearance),
		Background: bg,
		Text:       txt,
		LineNumber: st.LineNumber,
		Added:      st.VersionControlAdded,
		Deleted:    st.VersionControlDeleted,
		Syntax:     syn,
	}, nil
}
