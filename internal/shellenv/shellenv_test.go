package shellenv

import (
	"strings"
	"testing"
)

func TestParseShellProbeAndAllowlist(t *testing.T) {
	raw := "welcome banner\n__GODIFF_PATH__/opt/homebrew/bin:/usr/bin__END__" +
		"__GODIFF_ENV__HOME=/Users/me\n" +
		"HTTP_PROXY=http://127.0.0.1:7890\n" +
		"https_proxy=http://127.0.0.1:7890\n" +
		"ANTHROPIC_BASE_URL=https://api.example.com\n" +
		"OPENAI_API_KEY=sk-test\n" +
		"RANDOM_SECRET=should_not_import\n" +
		"SSL_CERT_FILE=/tmp/cert.pem\n" +
		"__END__trailing\n"

	sp, envMap := parseShellProbe(raw)
	if sp != "/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("path = %q", sp)
	}
	for _, want := range []string{"HTTP_PROXY", "https_proxy", "ANTHROPIC_BASE_URL", "OPENAI_API_KEY", "SSL_CERT_FILE"} {
		if envMap[want] == "" {
			t.Fatalf("expected %s to be imported", want)
		}
	}
	if _, ok := envMap["RANDOM_SECRET"]; ok {
		t.Fatalf("RANDOM_SECRET should not be imported")
	}
	if _, ok := envMap["HOME"]; ok {
		t.Fatalf("HOME should not be imported")
	}
}

func TestMergeEnvironPreservesExisting(t *testing.T) {
	base := []string{"PATH=/usr/bin", "HTTP_PROXY=http://override:1234", "FOO=bar"}
	extra := map[string]string{
		"HTTP_PROXY":         "http://shell:7890",
		"ANTHROPIC_API_KEY":  "k1",
		"DISALLOWED_VAR":     "nope",
	}
	merged := mergeEnviron(base, "/opt/homebrew/bin:/usr/bin", extra)
	got := map[string]string{}
	for _, kv := range merged {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	if got["PATH"] != "/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("PATH = %q", got["PATH"])
	}
	if got["HTTP_PROXY"] != "http://override:1234" {
		t.Fatalf("existing HTTP_PROXY overridden: %q", got["HTTP_PROXY"])
	}
	if got["ANTHROPIC_API_KEY"] != "k1" {
		t.Fatalf("ANTHROPIC_API_KEY = %q", got["ANTHROPIC_API_KEY"])
	}
	if _, ok := got["DISALLOWED_VAR"]; ok {
		t.Fatalf("DISALLOWED_VAR should not be included")
	}
}
