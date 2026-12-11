package remote

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// RunNoInput runs cmd with its stdin closed from the start, copying stdout
// and stderr to the given writers (nil discards) as they arrive. It is for
// programs that wait for the end of their input before doing anything, as
// agent CLIs given a prompt do; Cmd.Run sends no end of input at all.
// A non-zero exit is a result, not an error. When ctx ends, the process is
// killed.
func RunNoInput(ctx context.Context, cmd *sandbox.Cmd, stdout, stderr io.Writer) (exit sandbox.ProcessExit, err error) {
	proc, err := cmd.Start(ctx)
	if err != nil {
		return exit, err
	}
	defer func() {
		if err != nil {
			kill(ctx, proc)
		}
	}()
	att, err := proc.Attach(ctx)
	if err != nil {
		return exit, err
	}
	defer func() { _ = att.Close() }()
	_ = att.Stdin().Close()

	outR, errR := att.Streams()
	var wg sync.WaitGroup
	var outErr, errErr error
	wg.Go(func() { outErr = copyTo(stdout, outR) })
	wg.Go(func() { errErr = copyTo(stderr, errR) })
	wg.Wait()
	if err := errors.Join(outErr, errErr); err != nil {
		return exit, err
	}
	return att.Wait()
}

// MirrorDir makes dst in to a copy of src in from: what dst held is
// deleted, then src is streamed across as a tar archive, from one sandbox
// to the other without passing through this machine's disk.
func MirrorDir(ctx context.Context, from *sandbox.Sandbox, src string, to *sandbox.Sandbox, dst string) error {
	pr, pw := io.Pipe()
	var recvErr bytes.Buffer
	receiver, err := StartPipe(ctx, to, Command{Argv: []string{"sh", "-c",
		`mkdir -p "$1" && find "$1" -mindepth 1 -delete && tar -xzf - -C "$1"`, "sh", dst}}, pr, nil, &recvErr)
	if err != nil {
		return err
	}
	var sendErr bytes.Buffer
	sent, err := Pipe(ctx, from, Command{Argv: []string{"tar", "-czf", "-", "-C", src, "."}}, nil, pw, &sendErr)
	_ = pw.CloseWithError(err)
	received, recvWaitErr := receiver.Wait()
	_ = pr.Close()
	if err == nil {
		err = ExitErr("mirror: read "+src, sent, sendErr.Bytes())
	}
	if recvWaitErr == nil {
		recvWaitErr = ExitErr("mirror: write "+dst, received, recvErr.Bytes())
	}
	return errors.Join(err, recvWaitErr)
}
