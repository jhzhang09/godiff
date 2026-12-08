package gitlab

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/proc"
	"github.com/egoist/godiff/internal/shellenv"
)

// NormalizeHost canonicalizes a GitLab hostname, stripping scheme/path and
// defaulting empty hosts to "gitlab.com".
func NormalizeHost(host string) string {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "https://")
	h = strings.TrimPrefix(h, "http://")
	if i := strings.IndexByte(h, '/'); i >= 0 {
		h = h[:i]
	}
	h = strings.ToLower(strings.TrimSpace(h))
	if h == "" {
		return "gitlab.com"
	}
	return h
}

var glabTokenLookup = lookupGlabToken

func lookupGlabToken(host string) string {
	glab, err := shellenv.LookPath("glab")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, glab, "config", "get", "token", "--host", host)
	proc.HideConsole(cmd)
	cmd.Env = shellenv.Environ()
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Token returns the GitLab token for host from host-scoped config, legacy
// gitlab.com config, GITLAB_HOST-matched environment variables, or the glab CLI.
func Token(configured string, perHost map[string]string, host string) string {
	target := NormalizeHost(host)
	for k, v := range perHost {
		if NormalizeHost(k) == target {
			if t := strings.TrimSpace(v); t != "" {
				return t
			}
		}
	}
	if target == "gitlab.com" {
		if t := strings.TrimSpace(configured); t != "" {
			return t
		}
	}
	envHost := NormalizeHost(os.Getenv("GITLAB_HOST"))
	if target == envHost {
		for _, env := range []string{"GITLAB_TOKEN", "GL_TOKEN"} {
			if t := strings.TrimSpace(os.Getenv(env)); t != "" {
				return t
			}
		}
	}
	return glabTokenLookup(target)
}
