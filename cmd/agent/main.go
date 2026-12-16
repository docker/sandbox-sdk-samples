// agent is a coding agent from the terminal: Claude decides, a sandbox
// executes. The model gets a whole Linux machine to install, build, run and
// break things in, and your laptop is never touched. Optionally ship a
// project in with -dir and get the result back with -o.
//
//	export ANTHROPIC_API_KEY=...
//	agent 'write a python script that prints the first 20 primes, and run it'
//	agent -dir ./myproject -o ./myproject-after 'add unit tests and make them pass'
//	agent                       # interactive: one prompt per line, same sandbox
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/agent"
	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/remote"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
	"github.com/docker/sandbox-sdk-samples/internal/toolbox"
)

func main() {
	var (
		model    = flag.String("model", string(agent.DefaultModel), "Claude model")
		dir      = flag.String("dir", "", "local project to upload into the workspace first")
		out      = flag.String("o", "", "local directory to download the workspace into at the end")
		keep     = flag.Bool("keep", false, "keep the sandbox afterwards")
		maxTurns = flag.Int("max-turns", 40, "model calls per prompt")
	)
	flag.Parse()

	cli.Main(func(ctx context.Context) error {
		if os.Getenv("ANTHROPIC_API_KEY") == "" {
			return fmt.Errorf("set ANTHROPIC_API_KEY")
		}
		client, err := sbx.NewClient()
		if err != nil {
			return err
		}
		box, cleanup, err := sbx.Ephemeral(ctx, client, "agent", sbx.UniqueName("agent"), sandbox.WithSpecTimeout(2*time.Hour))
		if err != nil {
			return err
		}
		if *keep {
			defer fmt.Fprintln(os.Stderr, "kept", box)
		} else {
			defer cleanup()
		}
		fmt.Fprintln(os.Stderr, resultStyle.Render("sandbox "+box.ID()))

		if *dir != "" {
			if err := remote.UploadDir(ctx, box, *dir, toolbox.Workdir, remote.SkipVCS); err != nil {
				return err
			}
		}

		a := agent.New(anthropic.NewClient() /* reads ANTHROPIC_API_KEY */, toolbox.New(), box,
			agent.Options{Model: anthropic.Model(*model), MaxTurns: *maxTurns})
		sink := printer(os.Stdout)
		if prompt := strings.Join(flag.Args(), " "); prompt != "" {
			err = a.Ask(ctx, prompt, sink)
		} else {
			err = repl(ctx, a, sink)
		}
		if err != nil {
			return err
		}

		if *out != "" {
			if err := remote.DownloadDir(ctx, box, toolbox.Workdir, *out); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, resultStyle.Render("workspace downloaded to "+*out))
		}
		return nil
	})
}

func repl(ctx context.Context, a *agent.Agent, sink agent.Sink) error {
	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Fprint(os.Stderr, toolStyle.Render("\n› "))
		if !in.Scan() {
			return in.Err()
		}
		prompt := strings.TrimSpace(in.Text())
		if prompt == "" {
			continue
		}
		if err := a.Ask(ctx, prompt, sink); err != nil {
			return err
		}
	}
}
