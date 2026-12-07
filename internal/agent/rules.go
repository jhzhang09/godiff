package agent

import (
	"os"
	"path/filepath"
	"strings"
)

const maxRepoRulesBytes = 16 * 1024

// LoadRepoRules checks .godiff/rules.md, .godiff/REVIEW.md, and REVIEW.md in repoRoot.
// It returns the trimmed content (capped at 16KB) and the relative path found.
func LoadRepoRules(repoRoot string) (content, relPath string) {
	if repoRoot == "" {
		return "", ""
	}
	candidates := []string{
		filepath.Join(".godiff", "rules.md"),
		filepath.Join(".godiff", "REVIEW.md"),
		"REVIEW.md",
	}
	for _, rel := range candidates {
		abs := filepath.Join(repoRoot, rel)
		data, err := os.ReadFile(abs)
		if err != nil {
			continue
		}
		if len(data) > maxRepoRulesBytes {
			data = data[:maxRepoRulesBytes]
		}
		txt := strings.TrimSpace(string(data))
		if txt != "" {
			return txt, filepath.ToSlash(rel)
		}
	}
	return "", ""
}
