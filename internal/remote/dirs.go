package remote

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Skip reports whether a path (relative to the packed root, slash
// separated) is left out of an upload.
type Skip func(rel string, d fs.DirEntry) bool

// SkipVCS leaves out version-control and dependency directories that are
// large and rebuilt inside the sandbox anyway.
func SkipVCS(rel string, d fs.DirEntry) bool {
	if !d.IsDir() {
		return false
	}
	switch d.Name() {
	case ".git", "node_modules", ".venv", "__pycache__":
		return true
	}
	return false
}

// UploadDir copies the local directory src into dst inside box.
func UploadDir(ctx context.Context, box *sandbox.Sandbox, src, dst string, skip Skip) error {
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(packDir(pw, src, skip)) }()

	var stderr bytes.Buffer
	c := Command{Argv: []string{"sh", "-c", `mkdir -p "$1" && tar -xzf - -C "$1"`, "sh", dst}}
	exit, err := Pipe(ctx, box, c, pr, nil, &stderr)
	_ = pr.Close()
	if err != nil {
		return err
	}
	return ExitErr("upload", exit, stderr.Bytes())
}

// DownloadDir copies the directory src inside box into the local dst.
func DownloadDir(ctx context.Context, box *sandbox.Sandbox, src, dst string) error {
	pr, pw := io.Pipe()
	unpacked := make(chan error, 1)
	go func() {
		err := unpackDir(pr, dst)
		pr.CloseWithError(err) // unblock the writer if we stopped early
		unpacked <- err
	}()

	var stderr bytes.Buffer
	c := Command{Argv: []string{"tar", "-czf", "-", "-C", src, "."}}
	exit, runErr := Pipe(ctx, box, c, nil, pw, &stderr)
	_ = pw.Close()
	unpackErr := <-unpacked
	if runErr == nil {
		runErr = ExitErr("download", exit, stderr.Bytes())
	}
	return errors.Join(runErr, unpackErr)
}

// DownloadFile streams the file src inside box to the local path dst, at
// any size.
func DownloadFile(ctx context.Context, box *sandbox.Sandbox, src, dst string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	exit, err := Pipe(ctx, box, Command{Argv: []string{"cat", "--", src}}, nil, f, &stderr)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = ExitErr("download "+src, exit, stderr.Bytes())
	}
	if err != nil {
		_ = os.Remove(dst)
	}
	return err
}

func packDir(w io.Writer, root string, skip Skip) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if skip != nil && skip(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(path); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = rel
		// The sandbox user owns what we upload, whatever our local uid is.
		hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		_, err = io.Copy(tw, f)
		return err
	})
	return errors.Join(err, tw.Close(), gz.Close())
}

func unpackDir(r io.Reader, dst string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	root, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := within(root, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := writeFile(target, tr, hdr.FileInfo().Mode().Perm()); err != nil {
				return err
			}
		default:
			// Symlinks and devices from a sandbox are not trusted on the host.
		}
	}
}

// within resolves name under root and refuses anything that escapes it.
func within(root, name string) (string, error) {
	target := filepath.Join(root, filepath.FromSlash(name))
	if target != root && !strings.HasPrefix(target, root+string(filepath.Separator)) {
		return "", fmt.Errorf("refusing archive entry outside the destination: %q", name)
	}
	return target, nil
}

func writeFile(path string, r io.Reader, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o200)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}
