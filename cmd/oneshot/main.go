// oneshot runs one command in a brand-new sandbox, streams its output and
// exits with its exit code, then deletes the sandbox. Think `docker run --rm`
// with a microVM underneath.
//
//	oneshot -- python3 -c 'import platform; print(platform.uname())'
//	cat data.csv | oneshot -- python3 -c 'import sys; print(len(sys.stdin.readlines()))'
//	oneshot -t -- bash            # interactive, on a pseudo-terminal
//	oneshot -kit docker.io/sbx/shell:latest -env FOO=bar -- sh -c 'echo $FOO'
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	sandbox "github.com/docker/sandbox-sdk/go"
	"golang.org/x/term"

	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/remote"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

func main() {
	var (
		tty  = flag.Bool("t", false, "run on a pseudo-terminal attached to this terminal")
		keep = flag.Bool("keep", false, "keep the sandbox instead of deleting it")
		kit  = flag.String("kit", "", "workload kit (default: the deployment's)")
		dir  = flag.String("w", "", "working directory inside the sandbox")
		env  cli.KeyValues
	)
	flag.Var(&env, "env", "environment variable KEY=VALUE (repeatable)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: oneshot [flags] -- command [args...]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}

	cli.Main(func(ctx context.Context) error {
		return run(ctx, flag.Args(), *tty, *keep, *kit, *dir, env.Map())
	})
}

func run(ctx context.Context, argv []string, tty, keep bool, kit, dir string, env map[string]string) error {
	client, err := sbx.NewClient()
	if err != nil {
		return err
	}

	opts := []sandbox.CreateOption{}
	if kit != "" {
		opts = append(opts, sandbox.WithSpecKit(kit))
	}
	box, cleanup, err := sbx.Ephemeral(ctx, client, "oneshot", sbx.UniqueName("oneshot"), opts...)
	if err != nil {
		return err
	}
	if keep {
		fmt.Fprintln(os.Stderr, "keeping", box)
	} else {
		defer cleanup()
	}

	if tty {
		cmd := box.Command(argv[0], argv[1:]...)
		cmd.Env, cmd.Dir = remote.Environ(env), dir
		cmd.Console = sandbox.CurrentConsole()
		return exitCode(cmd.Run(ctx))
	}
	// Without a terminal, stdin is forwarded when it is piped in.
	var stdin io.Reader
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		stdin = os.Stdin
	}
	exit, err := remote.Pipe(ctx, box, remote.Command{Argv: argv, Env: env, Dir: dir}, stdin, os.Stdout, os.Stderr)
	if err != nil {
		return err
	}
	return codeOf(exit)
}

// exitCode passes the remote command's exit code through as ours.
func exitCode(err error) error {
	var exitErr *sandbox.ExitError
	if errors.As(err, &exitErr) {
		return codeOf(exitErr.ProcessExit)
	}
	return err
}

func codeOf(exit sandbox.ProcessExit) error {
	if exit.ExitCode == 0 {
		return nil
	}
	return cli.ExitCode{Code: exit.ExitCode}
}
