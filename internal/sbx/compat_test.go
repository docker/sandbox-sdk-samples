package sbx

import (
	"encoding/json"
	"testing"
)

func TestRenameLaunchMovesTheOldFormToCommands(t *testing.T) {
	old := `{"kits":[],"launch":{"cmd":["claude"],"interactive_cmd":["claude","-i"],"sessions":{"prompt":["claude","-p","--","{{.Prompt}}"]},"user":"1000"}}`

	var got struct {
		Launch   json.RawMessage `json:"launch"`
		Commands struct {
			Entrypoint  []string `json:"entrypoint"`
			Interactive []string `json:"interactive"`
			Sessions    struct {
				Prompt []string `json:"prompt"`
			} `json:"sessions"`
			User string `json:"user"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(renameLaunch([]byte(old)), &got); err != nil {
		t.Fatal(err)
	}

	c := got.Commands
	if got.Launch != nil || len(c.Entrypoint) != 1 || len(c.Interactive) != 2 || len(c.Sessions.Prompt) != 4 || c.User != "1000" {
		t.Fatalf("got %+v, launch %s", c, got.Launch)
	}
}

func TestRenameLaunchLeavesTheNewFormAlone(t *testing.T) {
	answer := `{"commands":{"entrypoint":["bash"]},"launch":{"cmd":["stale"]}}`

	if got := string(renameLaunch([]byte(answer))); got != answer {
		t.Fatalf("got %s, want it unchanged", got)
	}
}
