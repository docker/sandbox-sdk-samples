package arena

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/docker/sandbox-sdk-samples/internal/sbx"
	sandbox "github.com/docker/sandbox-sdk/go"
)

// provision begins the create and follows its operation until the sandbox runs.
func (l *lane) provision(ctx context.Context) (*sandbox.Sandbox, error) {
	l.setPhase(PhaseProvisioning)
	cfg := l.race.cfg
	opts := []sandbox.CreateOption{
		sandbox.WithDisplayName(l.race.sandboxName(l.agent)),
		sandbox.WithKit(l.agent.Kit),
		sandbox.WithTimeout(cfg.SandboxTimeout),
		sandbox.WithOnTimeout(sandbox.OnTimeoutDelete),
		sbx.AppLabels(AppName),
		sandbox.WithLabels(map[string]string{"arena-race": l.race.id, "arena-agent": l.agent.ID}),
	}
	if cfg.Repo != "" {
		opts = append(opts, sandbox.WithKitArgs(githubCloneKit, map[string]string{"repo": cfg.Repo}))
	}
	op, err := l.race.client.Sandboxes.BeginCreate(ctx, opts...)
	if err != nil {
		return nil, err
	}
	l.race.track(op.ResourceID())
	l.update(func(v *LaneView) {
		v.SandboxID, v.OperationID, v.OperationStatus = op.ResourceID(), op.State().ID, string(op.State().Status)
	})

	// Wait polls the operation; mirror its state while it does.
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				st := op.State()
				l.update(func(v *LaneView) { v.OperationID, v.OperationStatus = st.ID, string(st.Status) })
			}
		}
	}()
	box, err := op.Wait(ctx)
	close(done)
	if err != nil {
		var opErr *sandbox.OperationError
		if errors.As(err, &opErr) && opErr.State.Failure != nil {
			return nil, fmt.Errorf("%s: %s", opErr.State.Failure.Reason, opErr.State.Failure.Message)
		}
		return nil, err
	}
	l.update(func(v *LaneView) { v.OperationStatus = string(sandbox.OperationStatusSucceeded) })
	return box, nil
}

// prepare finds the working copy and commits a baseline, so the diff is exactly what the agent did.
func (l *lane) prepare(ctx context.Context, box *sandbox.Sandbox) (baseline string, err error) {
	l.setPhase(PhasePreparing)
	dir := workspaceDir
	if l.race.cfg.Repo != "" {
		dir = repoDir
		if err := waitForRepo(ctx, box); err != nil {
			return "", err
		}
	}
	script := `set -e
git config --global user.email arena@sandbox.local
git config --global user.name "Agent Arena"
git config --global init.defaultBranch main
[ -d .git ] || git init -q
mkdir -p .git/info
printf '%s\n' ` + shellWords(excludedFromDiff) + ` >> .git/info/exclude
git add -A
git commit -q --allow-empty --no-verify -m "arena baseline"
git rev-parse HEAD`
	res, err := l.exec(ctx, box, dir, "sh", "-c", script)
	if err != nil {
		return "", err
	}
	l.update(func(v *LaneView) { v.WorkDir = dir })
	return strings.TrimSpace(string(res.Stdout)), nil
}

// waitForRepo waits for the clone the github-clone kit makes at create time.
func waitForRepo(ctx context.Context, box *sandbox.Sandbox) error {
	deadline := time.Now().Add(2 * time.Minute)
	for {
		res, err := box.Command("test", "-d", repoDir+"/.git").Exec(ctx)
		if err == nil && res.ExitCode == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the repository was not cloned into %s", repoDir)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// holdUntilAttached wraps a command so it waits for one line of stdin before it runs. Released
// once attached, the command's output is read live from its first byte, rather than replayed
// from what the API retains, which a fast writer can overrun before the attach lands.
func holdUntilAttached(argv []string) []string {
	return append([]string{"sh", "-c", `read -r _ && exec "$@"`, "arena"}, argv...)
}

// runAgent starts the agent headless and turns its output into events until it exits.
func (l *lane) runAgent(ctx context.Context, box *sandbox.Sandbox) error {
	cfg := l.race.cfg
	argv := holdUntilAttached(l.agent.argv(contestPrompt(cfg.Task, cfg.Verify)))
	cmd := box.Command(argv[0], argv[1:]...)
	cmd.WorkingDir = l.snapshot().WorkDir
	agentCtx, cancel := context.WithTimeout(ctx, cfg.AgentTimeout)
	defer cancel()

	process, err := cmd.Start(agentCtx, sandbox.WithTag("arena-agent"), sandbox.WithLabel(l.agent.Name))
	if err != nil {
		return fmt.Errorf("start agent: %w", err)
	}
	started := time.Now()
	l.mu.Lock()
	l.process = process
	l.mu.Unlock()
	l.update(func(v *LaneView) { v.Phase, v.ProcessID, v.AgentStartedAt = PhaseRunning, process.ID(), &started })

	parser := l.agent.newParser()
	exit, err := l.follow(agentCtx, process, parser)
	if err != nil {
		// Cancelled, out of time, or no longer followed: the agent must not keep changing
		// the workspace while it is verified and diffed.
		killCtx, cancelKill := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		_ = process.Signal(killCtx, sandbox.SignalKill)
		cancelKill()
		if agentCtx.Err() != nil && ctx.Err() == nil {
			err = fmt.Errorf("agent ran out of time after %s", cfg.AgentTimeout)
		}
	}
	ended := time.Now()
	l.update(func(v *LaneView) {
		v.AgentEndedAt, v.Summary = &ended, parser.Summary()
		if err == nil {
			v.ExitCode = &exit.ExitCode
		}
	})
	switch {
	case err != nil:
		return err
	case exit.ExitCode != 0 && !l.wasStopped():
		return fmt.Errorf("agent exited with code %d", exit.ExitCode)
	}
	return nil
}

// follow attaches to the agent, releases it (see holdUntilAttached), closes its stdin, which
// headless agent CLIs wait for, and reads its output: JSON lines on stdout become events,
// everything else goes to the raw log.
func (l *lane) follow(ctx context.Context, process *sandbox.Process, parser Parser) (sandbox.ProcessExit, error) {
	att, err := process.Attach(ctx)
	if err != nil {
		return sandbox.ProcessExit{}, err
	}
	defer func() { _ = att.Close() }()
	if _, err := att.Stdin().Write([]byte("\n")); err != nil {
		return sandbox.ProcessExit{}, err
	}
	if err := att.Stdin().Close(); err != nil {
		return sandbox.ProcessExit{}, err
	}

	var stdout, stderr lineBuffer
	for chunk, err := range att.OutputChunked() {
		if err != nil {
			return sandbox.ProcessExit{}, err
		}
		if chunk.Stream == sandbox.OutputStreamStderr {
			stderr.write(chunk.Data, func(line []byte) { l.log("stderr │ " + string(line)) })
			continue
		}
		stdout.write(chunk.Data, func(line []byte) { l.feed(parser, line) })
	}
	stdout.flush(func(line []byte) { l.feed(parser, line) })
	stderr.flush(func(line []byte) { l.log("stderr │ " + string(line)) })
	return att.Wait()
}

func (l *lane) feed(parser Parser, line []byte) {
	events := parser.Feed(line)
	if len(events) == 0 {
		l.log(string(line))
	}
	for _, e := range events {
		l.record(e)
	}
}

// verify runs the race's verification command where the agent worked.
func (l *lane) verify(ctx context.Context, box *sandbox.Sandbox) {
	command := l.race.cfg.Verify
	// Run and its forms never close stdin, so a command that reads it would wait forever.
	cmd := box.Command("sh", "-c", "exec </dev/null\n"+command)
	cmd.WorkingDir = l.snapshot().WorkDir
	vctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	start := time.Now()
	out, err := cmd.CombinedOutput(vctx)
	result := &VerifyResult{Command: command, Output: tail(string(out), 6000), DurationMS: time.Since(start).Milliseconds()}
	var exitErr *sandbox.ExitError
	switch {
	case err == nil:
		result.Passed = true
	case errors.As(err, &exitErr):
		result.ExitCode = exitErr.ExitCode
	default:
		result.ExitCode = -1
		result.Output = strings.TrimSpace(result.Output + "\n" + describeError(err))
	}
	l.update(func(v *LaneView) { v.Verify = result })
}

// collect stages everything and diffs it against the baseline, so new files are included.
func (l *lane) collect(ctx context.Context, box *sandbox.Sandbox, baseline string) error {
	dir := l.snapshot().WorkDir
	numstat, err := l.exec(ctx, box, dir, "sh", "-c", "git add -A && git diff --cached --numstat "+baseline)
	if err != nil {
		return err
	}
	patch, err := l.exec(ctx, box, dir, "git", "-c", "core.pager=cat", "diff", "--cached", "--no-color", baseline)
	if err != nil {
		return err
	}
	text := string(patch.Stdout)
	if patch.Incomplete || len(text) > maxPatchBytes {
		text = clip(text, maxPatchBytes) + "\n[diff truncated]\n"
	}
	summary := parseNumstat(string(numstat.Stdout))
	l.mu.Lock()
	l.patch = text
	l.mu.Unlock()
	l.update(func(v *LaneView) { v.Diff = &summary })
	return nil
}

// exec runs a short command to completion and treats a non-zero exit as an error.
func (l *lane) exec(ctx context.Context, box *sandbox.Sandbox, dir string, name string, args ...string) (sandbox.ProcessExecResult, error) {
	cmd := box.Command(name, args...)
	cmd.WorkingDir = dir
	res, err := cmd.Exec(ctx)
	if err != nil {
		return res, err
	}
	if res.ExitCode != 0 {
		return res, fmt.Errorf("%s exited %d: %s", name, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
	}
	return res, nil
}

func parseNumstat(out string) DiffSummary {
	s := DiffSummary{Files: []DiffFile{}}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			continue
		}
		f := DiffFile{Path: fields[2]}
		if fields[0] == "-" {
			f.Binary = true
		} else {
			f.Added, _ = strconv.Atoi(fields[0])
			f.Removed, _ = strconv.Atoi(fields[1])
		}
		s.Added += f.Added
		s.Removed += f.Removed
		s.Files = append(s.Files, f)
	}
	return s
}

func shellWords(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

// lineBuffer splits a stream of chunks into lines.
type lineBuffer struct{ buf bytes.Buffer }

func (b *lineBuffer) write(data []byte, line func([]byte)) {
	b.buf.Write(data)
	for {
		i := bytes.IndexByte(b.buf.Bytes(), '\n')
		if i < 0 {
			return
		}
		l := bytes.TrimRight(b.buf.Next(i+1), "\r\n")
		if len(l) > 0 {
			line(append([]byte(nil), l...))
		}
	}
}

func (b *lineBuffer) flush(line func([]byte)) {
	if rest := bytes.TrimSpace(b.buf.Bytes()); len(rest) > 0 {
		line(append([]byte(nil), rest...))
	}
	b.buf.Reset()
}
