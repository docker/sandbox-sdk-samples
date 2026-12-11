package sbx

import (
	"regexp"
	"strings"
	"testing"
)

func TestUniqueNameKeepsOnlyLowercaseLettersDigitsAndDashes(t *testing.T) {
	cases := map[string]string{
		"ci-My Project_v2":       "ci-my-project-v2",
		"--":                     "sbx",
		"":                       "sbx",
		strings.Repeat("a", 100): strings.Repeat("a", 40),
	}
	for prefix, want := range cases {
		got := UniqueName(prefix)
		if !regexp.MustCompile(`^` + want + `-[0-9a-f]{6}$`).MatchString(got) {
			t.Errorf("UniqueName(%q) = %q, want %s-<6 hex>", prefix, got, want)
		}
	}
}
