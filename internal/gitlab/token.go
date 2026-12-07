package gitlab

import (
	"os"
	"os/exec"
	"strings"

	"github.com/egoist/godiff/internal/proc"
)

// Token returns the GitLab token from config, environment, or the glab CLI.
func Token(configured, host string) string {
	if t := strings.TrimSpace(configured); t != "" {
		return t
	}
	for _, env := range []string{"GITLAB_TOKEN", "GL_TOKEN"} {
		if t := strings.TrimSpace(os.Getenv(env)); t != "" {
			return t
		}
	}
	if host == "" {
		host = "gitlab.com"
	}
	cmd := exec.Command("glab", "config", "get", "token", "--host", host)
	proc.HideConsole(cmd)
	if out, err := cmd.Output(); err == nil {
		if t := strings.TrimSpace(string(out)); t != "" {
			return t
		}
	}
	return ""
}
