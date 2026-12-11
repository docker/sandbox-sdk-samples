package parley

import (
	"strings"
	"testing"
)

func TestTheActivityFeedHidesCodexRepeatingItsAnswer(t *testing.T) {
	log := "workdir: /home/agent/workspace\nexec\n/bin/sh -lc \"ls\"\n succeeded in 3ms:\ncodex\nmy whole answer\nsecond line\ntokens used\n14,221\n"
	var got []string
	w := &lineWriter{emit: func(l string) { got = append(got, l) }, echo: &echoFilter{}}

	_, _ = w.Write([]byte(log))

	if want := "workdir: /home/agent/workspace|exec|/bin/sh -lc \"ls\"| succeeded in 3ms:"; strings.Join(got, "|") != want {
		t.Fatalf("feed = %q", got)
	}
}
