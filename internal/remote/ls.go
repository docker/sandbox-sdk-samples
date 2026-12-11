package remote

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Entry is one item of a directory listing.
type Entry struct {
	Name    string    `json:"name"`
	Dir     bool      `json:"dir"`
	Link    bool      `json:"link"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

// ListDir lists the directory dir inside box, directories first, in one
// Exec. It needs GNU find, as Debian-based images have.
func ListDir(ctx context.Context, box *sandbox.Sandbox, dir string) ([]Entry, error) {
	// NUL-terminated records: a file name may contain anything but NUL and /.
	res, err := box.Command("find", dir, "-mindepth", "1", "-maxdepth", "1", "-printf", `%y\t%s\t%T@\t%f\0`).Exec(ctx)
	if err != nil {
		return nil, err
	}
	if err := ExitErr("list "+dir, sandbox.ProcessExit{ExitCode: res.ExitCode}, res.Stderr); err != nil {
		return nil, err
	}
	if res.Incomplete {
		return nil, fmt.Errorf("list %s: too many entries", dir)
	}
	entries, err := parseListing(string(res.Stdout))
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	return entries, nil
}

func parseListing(out string) ([]Entry, error) {
	var entries []Entry
	for _, rec := range strings.Split(out, "\x00") {
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, "\t", 4)
		if len(f) != 4 {
			return nil, fmt.Errorf("unexpected record %q", rec)
		}
		size, _ := strconv.ParseInt(f[1], 10, 64)
		secs, _ := strconv.ParseFloat(f[2], 64)
		entries = append(entries, Entry{
			Name:    f[3],
			Dir:     f[0] == "d",
			Link:    f[0] == "l",
			Size:    size,
			ModTime: time.Unix(0, int64(secs*float64(time.Second))),
		})
	}
	slices.SortFunc(entries, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return entries, nil
}
