package agent

import (
	"path/filepath"
	"strings"
)

var noiseBaseNames = map[string]bool{
	"go.sum":            true,
	"package-lock.json": true,
	"pnpm-lock.yaml":    true,
	"yarn.lock":         true,
	"cargo.lock":        true,
	"poetry.lock":       true,
	"gemfile.lock":      true,
	"composer.lock":     true,
	"bun.lock":          true,
	"bun.lockb":         true,
}

// IsNoiseFile reports whether path is a lockfile, vendored dependency, minified
// bundle, or generated source file that adds high token cost with low review value.
func IsNoiseFile(path string) bool {
	p := strings.ToLower(filepath.ToSlash(path))
	base := filepath.Base(p)
	if noiseBaseNames[base] {
		return true
	}
	if strings.HasSuffix(base, ".min.js") || strings.HasSuffix(base, ".min.css") ||
		strings.HasSuffix(base, ".pb.go") || strings.HasSuffix(base, "_gen.go") ||
		strings.HasSuffix(base, ".lock") {
		return true
	}
	for _, dir := range []string{"vendor/", "node_modules/", "dist/", "build/"} {
		if strings.HasPrefix(p, dir) || strings.Contains(p, "/"+dir) {
			return true
		}
	}
	return false
}

// FilterFilesForAI separates files to send in full vs noisy lock/generated files
// when skipNoise is true. If all files would be skipped, it keeps the original list.
func FilterFilesForAI(files []File, skipNoise bool) (included []File, skipped []string) {
	if !skipNoise {
		return files, nil
	}
	for _, f := range files {
		if IsNoiseFile(f.Path) {
			skipped = append(skipped, f.Path)
			continue
		}
		included = append(included, f)
	}
	if len(included) == 0 {
		return files, nil
	}
	return included, skipped
}
