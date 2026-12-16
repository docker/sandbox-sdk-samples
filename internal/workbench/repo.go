package workbench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/docker/sandbox-sdk-samples/internal/sbx"
	sandbox "github.com/docker/sandbox-sdk/go"
)

// RepoDir is where a session's repository is cloned, and where its agent works.
const RepoDir = "/project"

// Mixin kits every session gets alongside the agent's kits.
var commonKits = []string{"docker.io/sbx/git-identity:latest"}

const githubCloneKit = "docker.io/sbx/github-clone:latest"

// kitOptions composes an agent's kits with the repository mixins for where the sandbox runs.
// On cloud, github-clone clones the repository at create time; the local daemon does not accept
// github-clone (or SSH-agent kits) on sandbox creation, so local sessions clone after start.
func kitOptions(agent Agent, project Project, target sbx.Target) []sandbox.CreateOption {
	var opts []sandbox.CreateOption
	for _, k := range agent.Kits {
		opts = append(opts, sandbox.WithSpecKit(k))
	}
	if target != sbx.Local {
		args := map[string]string{"repo": project.Repo}
		if project.Ref != "" {
			args["ref"] = project.Ref
		}
		opts = append(opts, sandbox.WithSpecKitArgs(githubCloneKit, args))
	}
	for _, k := range commonKits {
		opts = append(opts, sandbox.WithSpecKit(k))
	}
	return opts
}

var repoPattern = regexp.MustCompile(`^(?:https?://github\.com/|git@github\.com:|ssh://git@github\.com/)?([A-Za-z0-9-]+)/([A-Za-z0-9._-]+?)(?:\.git)?/?$`)

// ParseRepo reads owner/name from what a person types: owner/name, or an HTTPS or SSH GitHub URL.
func ParseRepo(s string) (string, error) {
	m := repoPattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", fmt.Errorf("%q is not a GitHub repository (owner/name or a github.com URL)", s)
	}
	return m[1] + "/" + m[2], nil
}

// ProjectFromFolder reads the GitHub repository and branch of a local checkout from its origin.
func ProjectFromFolder(ctx context.Context, dir string) (Project, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Project{}, err
	}
	remote, err := gitOutput(ctx, abs, "remote", "get-url", "origin")
	if err != nil {
		return Project{}, fmt.Errorf("%s has no origin remote: %w", abs, err)
	}
	repo, err := ParseRepo(remote)
	if err != nil {
		return Project{}, err
	}
	p := Project{Repo: repo, Path: abs, Name: filepath.Base(abs)}
	if branch, err := gitOutput(ctx, abs, "rev-parse", "--abbrev-ref", "HEAD"); err == nil && branch != "HEAD" {
		p.Ref = branch
	}
	return p, nil
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// Diff is what a session changed in its repository since the clone: commits and edits alike.
type Diff struct {
	Files   []DiffFile `json:"files"`
	Commits []Commit   `json:"commits"`
	Patch   string     `json:"patch"`
	Added   int        `json:"added"`
	Removed int        `json:"removed"`
}

// DiffFile is one changed file.
type DiffFile struct {
	Path    string `json:"path"`
	Status  string `json:"status"` // added, modified, deleted, renamed
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary"`
}

// Commit is a commit the agent made.
type Commit struct {
	Hash    string    `json:"hash"`
	Subject string    `json:"subject"`
	Author  string    `json:"author"`
	Email   string    `json:"email"`
	At      time.Time `json:"at"`
}

// excluded keeps what agents build or install out of the diff.
var excluded = []string{"node_modules/", "__pycache__/", ".venv/", "venv/", ".pytest_cache/", "*.pyc", ".mypy_cache/", ".ruff_cache/", "target/", "dist/", ".cache/"}

// cloneIntoSandbox clones project into RepoDir inside a running sandbox. Used on local
// sandboxes where the daemon does not accept the github-clone kit at creation time.
func cloneIntoSandbox(ctx context.Context, box *sandbox.Sandbox, project Project) error {
	script := fmt.Sprintf(`set -eu
REPO=%s
REF=%s
DIR=%s
if [ -d "$DIR/.git" ]; then
  exit 0
fi
if [ ! -d "$DIR" ]; then
  mkdir -p "$DIR" 2>/dev/null || { sudo mkdir -p "$DIR" && sudo chown "$(id -u):$(id -g)" "$DIR"; }
fi
if [ -n "${GH_TOKEN:-}" ] || (command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1); then
  clone_repo() { gh repo clone "$REPO" "$DIR" -- "$@"; }
else
  clone_repo() { GIT_TERMINAL_PROMPT=0 git clone "$@" "https://github.com/$REPO" "$DIR"; }
fi
if [ -n "$REF" ]; then
  if ! clone_repo --depth 1 --branch "$REF" 2>/dev/null; then
    rm -rf "$DIR"
    mkdir -p "$DIR" 2>/dev/null || { sudo mkdir -p "$DIR" && sudo chown "$(id -u):$(id -g)" "$DIR"; }
    clone_repo
    commit=$(git -C "$DIR" rev-parse --verify --end-of-options "${REF}^{commit}")
    git -C "$DIR" checkout --detach "$commit"
  fi
else
  clone_repo --depth 1
fi`, shellWords([]string{project.Repo}), shellWords([]string{project.Ref}), shellWords([]string{RepoDir}))
	out, err := box.Command("sh", "-c", script).Output(ctx)
	var exitErr *sandbox.ExitError
	if errors.As(err, &exitErr) {
		msg := strings.TrimSpace(string(exitErr.Stderr))
		if msg == "" {
			msg = strings.TrimSpace(string(out))
		}
		return fmt.Errorf("clone %s: %s", project.Repo, msg)
	}
	if err != nil {
		return fmt.Errorf("clone %s: %w", project.Repo, err)
	}
	return nil
}

// cloneBaseline waits for the clone and returns its commit, which every diff is taken against.
func cloneBaseline(ctx context.Context, box *sandbox.Sandbox) (string, error) {
	script := `set -e
cd ` + RepoDir + `
mkdir -p .git/info
printf '%s\n' ` + shellWords(excluded) + ` >> .git/info/exclude
git rev-parse HEAD`
	deadline := time.Now().Add(2 * time.Minute)
	for {
		out, err := box.Command("sh", "-c", script).Output(ctx)
		if err == nil {
			return strings.TrimSpace(string(out)), nil
		}
		if time.Now().After(deadline) {
			var exitErr *sandbox.ExitError
			if errors.As(err, &exitErr) {
				err = errors.New(strings.TrimSpace(string(exitErr.Stderr)))
			}
			return "", fmt.Errorf("the repository was not cloned into %s: %w", RepoDir, err)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// scratchIndex stages everything in a copy of the index, so new files count in a diff while the
// agent's own staging area stays as it left it.
const scratchIndex = `tmp=$(mktemp); trap 'rm -f "$tmp"' EXIT
cp .git/index "$tmp" 2>/dev/null || :
export GIT_INDEX_FILE="$tmp"
git add -A
`

// readDiff diffs everything the agent changed, committed or not, against the baseline.
func readDiff(ctx context.Context, box *sandbox.Sandbox, baseline string) (Diff, error) {
	d := Diff{Files: []DiffFile{}, Commits: []Commit{}}
	numstat, err := repoOutput(ctx, box, scratchIndex+"git diff --cached --no-renames --numstat "+baseline)
	if err != nil {
		return d, err
	}
	names, err := repoOutput(ctx, box, scratchIndex+"git diff --cached --no-renames --name-status "+baseline)
	if err != nil {
		return d, err
	}
	status := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(names), "\n") {
		if code, path, ok := strings.Cut(line, "\t"); ok {
			status[path] = map[string]string{"A": "added", "D": "deleted", "M": "modified"}[code[:1]]
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(numstat), "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 {
			continue
		}
		file := DiffFile{Path: f[2], Status: status[f[2]], Binary: f[0] == "-"}
		file.Added, _ = strconv.Atoi(f[0])
		file.Removed, _ = strconv.Atoi(f[1])
		d.Added, d.Removed = d.Added+file.Added, d.Removed+file.Removed
		d.Files = append(d.Files, file)
	}
	if d.Patch, err = repoOutput(ctx, box, scratchIndex+"git -c core.pager=cat diff --cached --no-color --no-renames "+baseline); err != nil {
		return d, err
	}
	log, err := repoOutput(ctx, box, "git log --format='%H%x1f%s%x1f%an%x1f%ae%x1f%aI' "+baseline+"..HEAD")
	if err != nil {
		return d, err
	}
	for _, line := range strings.Split(strings.TrimSpace(log), "\n") {
		f := strings.Split(line, "\x1f")
		if len(f) != 5 {
			continue
		}
		at, _ := time.Parse(time.RFC3339, f[4])
		d.Commits = append(d.Commits, Commit{Hash: f[0], Subject: f[1], Author: f[2], Email: f[3], At: at})
	}
	return d, nil
}

// applyToCheckout applies a session's changes to the project's local checkout, as uncommitted changes.
func applyToCheckout(ctx context.Context, box *sandbox.Sandbox, baseline, dir string) error {
	patch, err := repoOutput(ctx, box, scratchIndex+"git -c core.pager=cat diff --cached --binary --no-color "+baseline)
	if err != nil {
		return err
	}
	if strings.TrimSpace(patch) == "" {
		return errors.New("the session changed nothing")
	}
	for _, args := range [][]string{{"apply", "--check", "-"}, {"apply", "-"}} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(patch)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("the changes do not apply to %s: %s", dir, strings.TrimSpace(stderr.String()))
		}
	}
	return nil
}

// repoOutput runs a shell script in the repository and returns its standard output. It streams,
// so a large diff is not cut at the cap of a one-shot exec.
func repoOutput(ctx context.Context, box *sandbox.Sandbox, script string) (string, error) {
	cmd := box.Command("sh", "-c", "exec </dev/null\n"+script)
	cmd.Dir = RepoDir
	out, err := cmd.Output(ctx)
	var exitErr *sandbox.ExitError
	if errors.As(err, &exitErr) {
		return "", fmt.Errorf("%s", strings.TrimSpace(string(exitErr.Stderr)))
	}
	return string(out), err
}

func shellWords(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}
