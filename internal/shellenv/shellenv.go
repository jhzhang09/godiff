// Package shellenv finds the programs of the user's shell: an app opened
// from Finder or the Dock has the system's PATH alone, without the
// directories of Homebrew, mise or npm where gh and the coding agents are.
package shellenv

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/godiff/internal/proc"
)

var (
	once     sync.Once
	path     string
	shellMap map[string]string
)

var allowedExactEnv = map[string]bool{
	"HTTP_PROXY":                     true,
	"HTTPS_PROXY":                    true,
	"ALL_PROXY":                      true,
	"NO_PROXY":                       true,
	"http_proxy":                     true,
	"https_proxy":                    true,
	"all_proxy":                      true,
	"no_proxy":                       true,
	"SSL_CERT_FILE":                  true,
	"SSL_CERT_DIR":                   true,
	"NODE_EXTRA_CA_CERTS":            true,
	"GIT_SSL_CAINFO":                 true,
	"REQUESTS_CA_BUNDLE":             true,
	"CURL_CA_BUNDLE":                 true,
	"GRPC_DEFAULT_SSL_ROOTS_FILE_PATH": true,
	"HOMEBREW_GITHUB_API_TOKEN":      true,
}

var allowedEnvPrefixes = []string{
	"ANTHROPIC_",
	"CLAUDE_",
	"OPENAI_",
	"CODEX_",
	"OPENCODE_",
	"PI_",
	"GH_",
	"GITHUB_",
	"GITLAB_",
	"GL_",
	"XDG_",
}

func isAllowedEnv(name string) bool {
	if allowedExactEnv[name] {
		return true
	}
	for _, p := range allowedEnvPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Path returns the app's own PATH, the user's shell's, and the usual
// directories of package managers after them. With GODIFF_NO_SHELL_PATH,
// as in tests, it is the app's own alone.
func Path() string {
	if os.Getenv("GODIFF_NO_SHELL_PATH") != "" {
		return os.Getenv("PATH")
	}
	once.Do(initShell)
	return path
}

func initShell() {
	sp, envMap := probeShell()
	path = mergePath(os.Getenv("PATH"), sp)
	shellMap = envMap
}

func mergePath(basePath, shPath string) string {
	dirs := filepath.SplitList(basePath)
	dirs = append(dirs, filepath.SplitList(shPath)...)
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS != "windows" {
		for _, d := range []string{".local/bin", ".local/share/mise/shims", ".bun/bin", ".opencode/bin", ".npm-global/bin", ".volta/bin", ".cargo/bin", "go/bin"} {
			dirs = append(dirs, filepath.Join(home, d))
		}
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin")
	}
	seen := map[string]bool{}
	var out []string
	for _, d := range dirs {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return strings.Join(out, string(os.PathListSeparator))
}

// probeShell asks the user's shell for its PATH and allowlisted env vars,
// as an interactive login shell sets them.
func probeShell() (string, map[string]string) {
	if runtime.GOOS == "windows" {
		return "", nil
	}
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Markers keep out what the shell's configuration prints.
	cmd := exec.CommandContext(ctx, sh, "-i", "-l", "-c", `printf "__GODIFF_PATH__%s__END__" "$PATH"; printf "__GODIFF_ENV__"; env; printf "__END__"`)
	proc.HideConsole(cmd)
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return "", nil
	}
	return parseShellProbe(string(out))
}

func parseShellProbe(s string) (string, map[string]string) {
	var sp string
	if start := strings.Index(s, "__GODIFF_PATH__"); start >= 0 {
		rest := s[start+len("__GODIFF_PATH__"):]
		if end := strings.Index(rest, "__END__"); end >= 0 {
			sp = rest[:end]
		}
	}
	envMap := map[string]string{}
	if start := strings.Index(s, "__GODIFF_ENV__"); start >= 0 {
		rest := s[start+len("__GODIFF_ENV__"):]
		if end := strings.LastIndex(rest, "__END__"); end >= 0 {
			for _, line := range strings.Split(rest[:end], "\n") {
				line = strings.TrimRight(line, "\r")
				k, v, ok := strings.Cut(line, "=")
				if !ok || k == "" || !isAllowedEnv(k) {
					continue
				}
				envMap[k] = v
			}
		}
	}
	return sp, envMap
}

// LookPath finds a program in Path.
func LookPath(name string) (string, error) {
	for _, dir := range filepath.SplitList(Path()) {
		p := filepath.Join(dir, name)
		if runtime.GOOS == "windows" {
			for _, ext := range []string{".exe", ".cmd", ".bat"} {
				if fi, err := os.Stat(p + ext); err == nil && !fi.IsDir() {
					return p + ext, nil
				}
			}
			continue
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

// Environ returns the app's environment with Path as its PATH and
// allowlisted shell variables merged in (without overriding existing vars).
func Environ() []string {
	p := Path()
	var extra map[string]string
	if os.Getenv("GODIFF_NO_SHELL_PATH") == "" {
		extra = shellMap
	}
	return mergeEnviron(os.Environ(), p, extra)
}

func mergeEnviron(base []string, mergedPath string, extra map[string]string) []string {
	present := map[string]bool{}
	out := make([]string, 0, len(base)+len(extra)+1)
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == "PATH" {
			continue
		}
		present[k] = true
		out = append(out, kv)
	}
	for k, v := range extra {
		if k == "PATH" || present[k] || !isAllowedEnv(k) {
			continue
		}
		out = append(out, k+"="+v)
	}
	return append(out, "PATH="+mergedPath)
}
