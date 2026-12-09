package agent

import (
	"errors"
	"slices"
	"testing"
)

func TestAgyModels(t *testing.T) {
	data := []byte("Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\nclaude-opus-5-5-low\tClaude Opus 5.5 (Low)\n\n")
	models := agyModels(data)
	if len(models) != 2 || models[0].ID != "gemini-4-neon-high" || models[1].Label != "Claude Opus 5.5 (Low)" {
		t.Fatalf("agyModels = %+v", models)
	}
	plain := agyModels([]byte("plain-model\n"))
	if len(plain) != 1 || plain[0].ID != "plain-model" {
		t.Fatalf("plain = %+v", plain)
	}
}

func TestCodexModelsEfforts(t *testing.T) {
	data := []byte(`{"models":[{"slug":"gpt-x","display_name":"GPT X","visibility":"list","priority":1,"supported_reasoning_levels":[{"effort":"low"},{"effort":"high"}]},{"slug":"hidden","visibility":"hide","priority":0}]}`)
	models, err := codexModels(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].Efforts != "low,high" {
		t.Fatalf("models = %+v", models)
	}
}

func TestLooksLikeModelError(t *testing.T) {
	for _, tc := range []struct {
		err  string
		want bool
	}{
		{"model gpt-x not found", true},
		{"The model is unavailable", true},
		{"unknown model: foo", true},
		{"invalid model name", true},
		{"timeout waiting for agent", false},
		{"invalid JSON schema", false},
		{"", false},
	} {
		var err error
		if tc.err != "" {
			err = errors.New(tc.err)
		}
		if got := looksLikeModelError(err); got != tc.want {
			t.Errorf("looksLikeModelError(%q) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestDropModelArgs(t *testing.T) {
	got := dropModelArgs([]string{"exec", "--json", "-m", "gpt-x", "-c", "model_reasoning_effort=high", "-c", "other=1", "-"})
	want := []string{"exec", "--json", "-c", "other=1", "-"}
	if !slices.Equal(got, want) {
		t.Errorf("dropModelArgs = %v, want %v", got, want)
	}
	got = dropModelArgs([]string{"-p", "--model", "sonnet", "--effort", "high", "--verbose"})
	want = []string{"-p", "--verbose"}
	if !slices.Equal(got, want) {
		t.Errorf("dropModelArgs = %v, want %v", got, want)
	}
}
