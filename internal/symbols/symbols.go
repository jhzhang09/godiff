// Package symbols provides lightweight, LSP-free definition lookup across a
// repository using language-aware declaration patterns.
package symbols

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Location is a candidate definition for an identifier.
type Location struct {
	Path    string
	Line    int
	Kind    string
	Text    string
	Snippet string
	score   int
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Find searches repoRoot for likely definitions of symbol, ranking matches in
// currentFile and its directory highest.
func Find(repoRoot, currentFile, symbol string) []Location {
	symbol = strings.TrimSpace(symbol)
	if repoRoot == "" || !identRe.MatchString(symbol) {
		return nil
	}

	var locs []Location
	seen := map[string]bool{}

	add := func(rel string, line int, text string) {
		rel = filepath.ToSlash(rel)
		key := rel + ":" + strconv.Itoa(line)
		if seen[key] {
			return
		}
		kind := matchDefinition(rel, symbol, text)
		if kind == "" {
			return
		}
		seen[key] = true
		score := 0
		if rel == currentFile {
			score += 100
		} else if currentFile != "" && filepath.Dir(rel) == filepath.Dir(currentFile) {
			score += 50
		}
		if kind == "func" || kind == "type" || kind == "class" {
			score += 10
		}
		locs = append(locs, Location{
			Path:    rel,
			Line:    line,
			Kind:    kind,
			Text:    strings.TrimSpace(text),
			Snippet: readSnippet(filepath.Join(repoRoot, filepath.FromSlash(rel)), line),
			score:   score,
		})
	}

	// Scan currentFile directly first (covers unsaved/untracked files too).
	if currentFile != "" {
		scanFile(filepath.Join(repoRoot, filepath.FromSlash(currentFile)), currentFile, symbol, add)
	}

	// Use git grep -n -I -F for fast tracked + untracked search.
	cmd := exec.Command("git", "-C", repoRoot, "grep", "-n", "-I", "-F", "--word-regexp", symbol)
	if out, err := cmd.Output(); err == nil {
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			rec := sc.Text()
			p1 := strings.IndexByte(rec, ':')
			if p1 <= 0 {
				continue
			}
			rest := rec[p1+1:]
			p2 := strings.IndexByte(rest, ':')
			if p2 <= 0 {
				continue
			}
			ln, err := strconv.Atoi(rest[:p2])
			if err != nil || ln <= 0 {
				continue
			}
			add(rec[:p1], ln, rest[p2+1:])
			if len(locs) >= 40 {
				break
			}
		}
	} else {
		// Pure-Go fallback walk when outside a git index or git grep fails.
		filepath.WalkDir(repoRoot, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" || name == "vendor" || name == "dist" || name == "build" {
					return filepath.SkipDir
				}
				return nil
			}
			if info, err := d.Info(); err == nil && info.Size() > 512*1024 {
				return nil
			}
			rel, err := filepath.Rel(repoRoot, p)
			if err == nil {
				scanFile(p, filepath.ToSlash(rel), symbol, add)
			}
			return nil
		})
	}

	slices.SortStableFunc(locs, func(a, b Location) int {
		if a.score != b.score {
			return b.score - a.score
		}
		if a.Path != b.Path {
			return strings.Compare(a.Path, b.Path)
		}
		return a.Line - b.Line
	})
	if len(locs) > 20 {
		locs = locs[:20]
	}
	return locs
}

func scanFile(abs, rel, symbol string, add func(string, int, string)) {
	data, err := os.ReadFile(abs)
	if err != nil || bytes.IndexByte(data, 0) >= 0 {
		return
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	line := 0
	for sc.Scan() {
		line++
		txt := sc.Text()
		if strings.Contains(txt, symbol) {
			add(rel, line, txt)
		}
	}
}

func readSnippet(abs string, center int) string {
	data, err := os.ReadFile(abs)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	start := max(0, center-3)
	end := min(len(lines), center+6)
	var b strings.Builder
	for i := start; i < end; i++ {
		b.WriteString(lines[i])
		if i+1 < end {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func matchDefinition(path, sym, line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "*") {
		return ""
	}
	q := regexp.QuoteMeta(sym)
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go":
		if regexp.MustCompile(`^func\s+(?:\([^)]+\)\s*)?` + q + `\s*[\[(]`).MatchString(trimmed) {
			return "func"
		}
		if regexp.MustCompile(`^type\s+` + q + `\b`).MatchString(trimmed) {
			return "type"
		}
		if regexp.MustCompile(`^(?:var|const)\s+` + q + `\b`).MatchString(trimmed) {
			return "var"
		}
		if regexp.MustCompile(`^` + q + `\s*(?:=|:=)`).MatchString(trimmed) {
			return "var"
		}
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		if regexp.MustCompile(`^(?:export\s+)?(?:default\s+)?(?:async\s+)?function\*?\s+` + q + `\b`).MatchString(trimmed) {
			return "func"
		}
		if regexp.MustCompile(`^(?:export\s+)?(?:abstract\s+)?class\s+` + q + `\b`).MatchString(trimmed) {
			return "class"
		}
		if regexp.MustCompile(`^(?:export\s+)?(?:interface|type|enum)\s+` + q + `\b`).MatchString(trimmed) {
			return "type"
		}
		if regexp.MustCompile(`^(?:export\s+)?(?:const|let|var)\s+` + q + `\b\s*(?::[^=]+)?=`).MatchString(trimmed) {
			return "var"
		}
	case ".py":
		if regexp.MustCompile(`^(?:async\s+)?def\s+` + q + `\s*\(`).MatchString(trimmed) {
			return "func"
		}
		if regexp.MustCompile(`^class\s+` + q + `\b`).MatchString(trimmed) {
			return "class"
		}
		if regexp.MustCompile(`^` + q + `\s*(?::[^=]+)?=`).MatchString(trimmed) {
			return "var"
		}
	case ".rs":
		if regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?fn\s+` + q + `\b`).MatchString(trimmed) {
			return "func"
		}
		if regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|type)\s+` + q + `\b`).MatchString(trimmed) {
			return "type"
		}
		if regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:const|static)\s+` + q + `\b`).MatchString(trimmed) {
			return "var"
		}
	default:
		if regexp.MustCompile(`^(?:export\s+)?(?:pub\s+)?(?:async\s+)?(?:func|fn|def|function)\s+` + q + `\b`).MatchString(trimmed) {
			return "func"
		}
		if regexp.MustCompile(`^(?:export\s+)?(?:pub\s+)?(?:class|struct|interface|type|enum)\s+` + q + `\b`).MatchString(trimmed) {
			return "type"
		}
	}
	return ""
}
