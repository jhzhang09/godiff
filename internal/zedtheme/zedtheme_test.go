package zedtheme

import "testing"

func TestParseZedTheme(t *testing.T) {
	raw := []byte(`{
  "themes": [
    {
      "name": "Sample Light",
      "appearance": "light",
      "style": {
        "editor.background": "#ffffff",
        "editor.foreground": "#24292f",
        "editor.line_number": "#8c959f",
        "version_control.added": "#1a7f37",
        "version_control.deleted": "#cf222e",
        "syntax": {
          "keyword": {"color": "#cf222e"},
          "string": {"color": "#0a3069"}
        }
      }
    },
    {
      "name": "Sample Dark",
      "appearance": "dark",
      "style": {
        "editor.background": "#0d1117",
        "editor.foreground": "#e6edf3",
        "syntax": {
          "keyword": {"color": "#ff7b72"}
        }
      }
    }
  ]
}`)
	light, err := Parse(raw, "light")
	if err != nil {
		t.Fatal(err)
	}
	if light.Name != "Sample Light" || light.Background != "#ffffff" || light.Syntax["keyword"] != "#cf222e" {
		t.Fatalf("unexpected light theme: %+v", light)
	}
	dark, err := Parse(raw, "dark")
	if err != nil {
		t.Fatal(err)
	}
	if dark.Name != "Sample Dark" || dark.Background != "#0d1117" || dark.Syntax["keyword"] != "#ff7b72" {
		t.Fatalf("unexpected dark theme: %+v", dark)
	}
}
