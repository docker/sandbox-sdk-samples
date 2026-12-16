package remote

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPackThenUnpackRoundTripsFilesAndSkipsVCSDirectories(t *testing.T) {
	src := t.TempDir()
	mustWrite(t, filepath.Join(src, "a.txt"), "alpha")
	mustWrite(t, filepath.Join(src, "sub", "b.txt"), "beta")
	mustWrite(t, filepath.Join(src, ".git", "HEAD"), "ref")
	var archive bytes.Buffer

	if err := packDir(&archive, src, SkipVCS); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := unpackDir(&archive, dst); err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]string{"a.txt": "alpha", "sub/b.txt": "beta"} {
		got, err := os.ReadFile(filepath.Join(dst, path))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", path, got, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, ".git")); !os.IsNotExist(err) {
		t.Errorf(".git was uploaded: %v", err)
	}
}

func TestUnpackRefusesAnEntryThatEscapesTheDestination(t *testing.T) {
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "../evil", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	_ = gz.Close()
	dst := t.TempDir()

	err := unpackDir(&archive, dst)

	if err == nil {
		t.Fatal("unpack accepted ../evil")
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(dst), "evil")); !os.IsNotExist(statErr) {
		t.Fatal("a file was written outside the destination")
	}
}

func TestCappedKeepsTheFirstBytesAndSignalsOnceWhenFull(t *testing.T) {
	calls := 0
	c := &capped{max: 5, full: func() { calls++ }}

	_, _ = c.Write([]byte("abc"))
	_, _ = c.Write([]byte("defg"))
	_, _ = c.Write([]byte("hij"))

	if c.String() != "abcde" || !c.truncated || calls != 1 {
		t.Fatalf("kept %q truncated=%v calls=%d; want \"abcde\" true 1", c.String(), c.truncated, calls)
	}
}

// Pipe fills a capped through io.Copy, which prefers an io.ReaderFrom when
// the writer has one: the cap must hold on that path too.
func TestCappedHoldsWhenFilledThroughIoCopy(t *testing.T) {
	calls := 0
	c := &capped{max: 5, full: func() { calls++ }}

	// Hide strings.Reader's WriteTo, as the attachment's reader has none.
	_, _ = io.Copy(c, struct{ io.Reader }{strings.NewReader("abcdefghij")})

	if c.String() != "abcde" || calls != 1 {
		t.Fatalf("kept %q calls=%d; want \"abcde\" 1", c.String(), calls)
	}
}

func TestParseListingSortsDirectoriesFirstAndKeepsOddNames(t *testing.T) {
	out := "f\t12\t1700000000.5\tb.txt\x00d\t4096\t1700000000\tzdir\x00f\t0\t1700000000\twith\ttab\x00"

	entries, err := parseListing(out)

	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, "|") != "zdir|b.txt|with\ttab" || !entries[0].Dir || entries[1].Size != 12 {
		t.Fatalf("got %+v", entries)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEnvironListsSortedKeyValueEntries(t *testing.T) {
	got := Environ(map[string]string{"B": "2", "A": "1=x", "C": ""})

	if want := []string{"A=1=x", "B=2", "C="}; !slices.Equal(got, want) {
		t.Fatalf("got %q; want %q", got, want)
	}
	if got := Environ(nil); got != nil {
		t.Fatalf("empty environment gave %q; want nil", got)
	}
}
