package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var fmtVerbRe = regexp.MustCompile(`%[sdvf%]`)

func TestI18nCompleteness(t *testing.T) {
	for k, enVal := range enDict {
		zhVal, ok := zhCNDict[k]
		if !ok || zhVal == "" {
			t.Errorf("missing zh-CN translation for key %q", k)
			continue
		}
		ev := fmtVerbRe.FindAllString(enVal, -1)
		zv := fmtVerbRe.FindAllString(zhVal, -1)
		if strings.Join(ev, ",") != strings.Join(zv, ",") {
			t.Errorf("format verb mismatch for %q: en=%v zh=%v", k, ev, zv)
		}
	}
	for k := range zhCNDict {
		if _, ok := enDict[k]; !ok {
			t.Errorf("extra zh-CN translation key %q not in enDict", k)
		}
	}
}

func TestI18nSourceKeysExist(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	callRe1 := regexp.MustCompile(`(?:w\.t|w\.tf|w\.tPeek|w\.tfPeek)\(\s*"([a-z0-9_.-]+)"`)
	callRe2 := regexp.MustCompile(`(?:tr|trf)\(\s*[a-zA-Z_][a-zA-Z0-9_.]*,\s*"([a-z0-9_.-]+)"`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "i18n.go" {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, m := range callRe1.FindAllStringSubmatch(string(data), -1) {
			keys = append(keys, m[1])
		}
		for _, m := range callRe2.FindAllStringSubmatch(string(data), -1) {
			keys = append(keys, m[1])
		}
		for _, key := range keys {
			if _, ok := enDict[key]; !ok {
				t.Errorf("%s references key %q missing from enDict", f, key)
			}
			if _, ok := zhCNDict[key]; !ok {
				t.Errorf("%s references key %q missing from zhCNDict", f, key)
			}
		}
	}
}

func TestActiveLangResolution(t *testing.T) {
	if got := activeLang(Settings{Language: "zh-CN"}); got != "zh-CN" {
		t.Fatalf("got %q, want zh-CN", got)
	}
	if got := activeLang(Settings{Language: "en"}); got != "en" {
		t.Fatalf("got %q, want en", got)
	}
	if got := trLang("zh-CN", "tab.tree"); got != "变更" {
		t.Fatalf("zh-CN tab.tree = %q", got)
	}
	if got := trLang("en", "tab.tree"); got != "Changes" {
		t.Fatalf("en tab.tree = %q", got)
	}
	if got := trLang("zh-CN", "unknown.key"); got != "unknown.key" {
		t.Fatalf("fallback = %q", got)
	}
}
