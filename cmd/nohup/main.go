// nohup runs long jobs in sandboxes you can walk away from. Close the
// laptop, come back tomorrow, read the logs. It keeps no local state: a job
// is a sandbox named nohup-<name> whose process is tagged "nohup".
//
//	nohup start train -- python3 -c 'import time; [print(i, flush=True) or time.sleep(1) for i in range(600)]'
//	nohup ls
//	nohup logs train          # what it printed so far
//	nohup logs -f train       # ... and follow it until it exits (Ctrl-C detaches, the job goes on)
//	nohup wait train          # block until it exits, with its exit code
//	nohup kill train          # SIGTERM (-signal kill for SIGKILL)
//	nohup rm train            # delete the sandbox
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

const (
	namePrefix = "nohup-"
	processTag = "nohup"
	startUsage = "start [-timeout 4h] [-kit ref] NAME -- command [args...]"
)

type command struct {
	usage string
	run   func(ctx context.Context, c *sandbox.Client, args []string) error
}

var commands = map[string]command{
	"start": {startUsage, start},
	"ls":    {"ls", list},
	"logs":  {"logs [-f] NAME", logs},
	"wait":  {"wait NAME", wait},
	"kill":  {"kill [-signal term] NAME", kill},
	"rm":    {"rm NAME", remove},
}

func main() {
	if len(os.Args) < 2 || commands[os.Args[1]].run == nil {
		fmt.Fprintln(os.Stderr, "usage: nohup <command>")
		for _, name := range []string{"start", "ls", "logs", "wait", "kill", "rm"} {
			fmt.Fprintln(os.Stderr, "  nohup", commands[name].usage)
		}
		os.Exit(2)
	}
	cmd := commands[os.Args[1]]
	cli.Main(func(ctx context.Context) error {
		client, err := sbx.NewClient()
		if err != nil {
			return err
		}
		return cmd.run(ctx, client, os.Args[2:])
	})
}

func start(ctx context.Context, c *sandbox.Client, args []string) error {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	timeout := fs.Duration("timeout", 4*time.Hour, "delete the sandbox after this long")
	kit := fs.String("kit", "", "workload kit")
	_ = fs.Parse(args)
	if fs.NArg() < 2 {
		return errors.New("usage: nohup " + startUsage)
	}
	name, argv := fs.Arg(0), fs.Args()[1:]
	if argv[0] == "--" { // flag parsing stopped at NAME, so the separator is still here
		argv = argv[1:]
	}
	if len(argv) == 0 {
		return errors.New("usage: nohup " + startUsage)
	}

	opts := []sandbox.CreateOption{sbx.AppLabels("nohup"), sandbox.WithSpecTimeout(*timeout)}
	if *kit != "" {
		opts = append(opts, sandbox.WithSpecKit(*kit))
	}
	box, err := c.Sandboxes.Create(ctx, append(opts, sandbox.WithCreateDisplayName(namePrefix+name))...)
	if errors.Is(err, sandbox.ErrNameInUse) {
		return fmt.Errorf("a job named %q exists; `nohup rm %s` first", name, name)
	}
	if err != nil {
		return err
	}
	proc, err := box.Command(argv[0], argv[1:]...).Start(ctx, sandbox.WithProcessTag(processTag), sandbox.WithProcessLabel(name))
	if err != nil {
		_ = sbx.Delete(ctx, box)
		return err
	}
	fmt.Printf("started %s: sandbox %s, process %s\n", name, box.ID(), proc.ID())
	fmt.Printf("  nohup logs -f %s\n", name)
	return nil
}

func list(ctx context.Context, c *sandbox.Client, _ []string) error {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "JOB\tSANDBOX\tSTATUS\tPROCESS\tSTARTED")
	for box, err := range c.Sandboxes.List(ctx, sandbox.ListSandboxesOptions{OrderBy: sandbox.SandboxOrderCreatedAtDesc}) {
		if err != nil {
			return err
		}
		name, ok := strings.CutPrefix(box.DisplayName(), namePrefix)
		if !ok {
			continue
		}
		procStatus, started := "-", "-"
		if box.Status() == sandbox.SandboxStatusRunning {
			if proc, err := job(ctx, box); err == nil {
				info := proc.Info()
				procStatus = string(info.Status)
				if info.ExitCode != nil {
					procStatus = fmt.Sprintf("exited (%d)", *info.ExitCode)
				}
				started = time.Since(info.CreatedAt).Round(time.Second).String() + " ago"
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", name, box.ID(), box.Status(), procStatus, started)
	}
	return w.Flush()
}

func logs(ctx context.Context, c *sandbox.Client, args []string) error {
	fs := flag.NewFlagSet("logs", flag.ExitOnError)
	follow := fs.Bool("f", false, "follow the output until the job exits")
	_ = fs.Parse(args)
	proc, err := lookup(ctx, c, fs.Arg(0))
	if err != nil {
		return err
	}
	// Print what exists, then (with -f) follow from exactly where that
	// read stopped: nothing is printed twice and nothing is missed.
	out, err := proc.ReadOutput(ctx, 0)
	if err != nil {
		return err
	}
	_, _ = os.Stdout.Write(out.Combined())
	if !*follow || out.Exited != nil {
		return nil
	}
	r := proc.FollowOutput(ctx, out.Position)
	defer func() { _ = r.Close() }()
	_, err = io.Copy(os.Stdout, r)
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "\ndetached; the job keeps running")
		return nil
	}
	return err
}

func wait(ctx context.Context, c *sandbox.Client, args []string) error {
	proc, err := lookup(ctx, c, firstArg(args))
	if err != nil {
		return err
	}
	exit, err := proc.Wait(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("exited with code %d (%s)\n", exit.ExitCode, exit.Reason)
	if exit.ExitCode != 0 {
		return cli.ExitCode{Code: exit.ExitCode}
	}
	return nil
}

func kill(ctx context.Context, c *sandbox.Client, args []string) error {
	fs := flag.NewFlagSet("kill", flag.ExitOnError)
	sig := fs.String("signal", string(sandbox.SignalTerm), "term, kill, int, hup, quit, usr1, usr2")
	_ = fs.Parse(args)
	proc, err := lookup(ctx, c, fs.Arg(0))
	if err != nil {
		return err
	}
	return proc.Signal(ctx, sandbox.Signal(*sig))
}

func remove(ctx context.Context, c *sandbox.Client, args []string) error {
	box, err := c.Sandboxes.GetByDisplayName(ctx, namePrefix+firstArg(args))
	if err != nil {
		return err
	}
	return box.Delete(ctx)
}

func lookup(ctx context.Context, c *sandbox.Client, name string) (*sandbox.Process, error) {
	if name == "" {
		return nil, errors.New("missing job name")
	}
	box, err := c.Sandboxes.GetByDisplayName(ctx, namePrefix+name)
	if errors.Is(err, sandbox.ErrNotFound) {
		return nil, fmt.Errorf("no job named %q", name)
	}
	if err != nil {
		return nil, err
	}
	return job(ctx, box)
}

// job finds the process `start` tagged in box.
func job(ctx context.Context, box *sandbox.Sandbox) (*sandbox.Process, error) {
	for proc, err := range box.Processes(ctx, sandbox.ListProcessesOptions{Tag: processTag, Limit: 1}) {
		return proc, err
	}
	return nil, fmt.Errorf("%s: no job process", box)
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}
