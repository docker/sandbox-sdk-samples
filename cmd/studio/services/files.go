package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/remote"
)

// Dialogs are the native file pickers the file service needs. An empty path
// with a nil error means the user cancelled.
type Dialogs interface {
	OpenFiles(title string) ([]string, error)
	OpenDirectory(title string) (string, error)
	SaveFile(title, filename string) (string, error)
}

// maxEditable bounds what the editor opens.
const maxEditable = 2 << 20

type FileContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Binary  bool   `json:"binary"`
	Size    int    `json:"size"`
}

// FileService browses, edits and transfers files in a sandbox.
type FileService struct {
	hub     *Hub
	dialogs Dialogs
}

func NewFileService(hub *Hub, dialogs Dialogs) *FileService {
	return &FileService{hub: hub, dialogs: dialogs}
}

func (s *FileService) List(ctx context.Context, sandboxID, dir string) ([]remote.Entry, error) {
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return nil, err
	}
	entries, err := remote.ListDir(ctx, box, dir)
	if entries == nil {
		entries = []remote.Entry{}
	}
	return entries, uiError(err)
}

// Read returns a file for the editor; binary files come back flagged and
// without content.
func (s *FileService) Read(ctx context.Context, sandboxID, p string) (FileContent, error) {
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return FileContent{}, err
	}
	data, err := remote.ReadFile(ctx, box, p)
	if err != nil {
		return FileContent{}, uiError(err)
	}
	fc := FileContent{Path: p, Size: len(data)}
	switch {
	case len(data) > maxEditable:
		return FileContent{}, fmt.Errorf("%s is too large to edit (%d bytes); download it instead", p, len(data))
	case !utf8.Valid(data) || strings.ContainsRune(string(data), 0):
		fc.Binary = true
	default:
		fc.Content = string(data)
	}
	return fc, nil
}

func (s *FileService) Write(ctx context.Context, sandboxID, p, content string) error {
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return err
	}
	return uiError(remote.WriteFile(ctx, box, p, []byte(content)))
}

func (s *FileService) Mkdir(ctx context.Context, sandboxID, p string) error {
	return s.run(ctx, sandboxID, "mkdir", "-p", "--", p)
}

func (s *FileService) Remove(ctx context.Context, sandboxID, p string) error {
	if p == "/" || strings.TrimSpace(p) == "" {
		return errors.New("refusing to remove " + p)
	}
	return s.run(ctx, sandboxID, "rm", "-rf", "--", p)
}

// Upload asks for local files and copies them into dir. It returns how many
// were copied; 0 when the user cancelled.
func (s *FileService) Upload(ctx context.Context, sandboxID, dir string) (int, error) {
	paths, err := s.dialogs.OpenFiles("Upload to " + dir)
	if err != nil || len(paths) == 0 {
		return 0, err
	}
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return 0, err
	}
	for i, local := range paths {
		info, err := os.Stat(local)
		if err != nil {
			return i, err
		}
		dst := path.Join(dir, filepath.Base(local))
		if info.IsDir() {
			err = remote.UploadDir(ctx, box, local, dst, remote.SkipVCS)
		} else {
			var data []byte
			if data, err = os.ReadFile(local); err == nil {
				err = remote.WriteFile(ctx, box, dst, data)
			}
		}
		if err != nil {
			return i, uiError(fmt.Errorf("%s: %w", local, err))
		}
	}
	return len(paths), nil
}

// UploadFolder asks for a local folder and copies it into dir.
func (s *FileService) UploadFolder(ctx context.Context, sandboxID, dir string) (bool, error) {
	local, err := s.dialogs.OpenDirectory("Upload a folder to " + dir)
	if err != nil || local == "" {
		return false, err
	}
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return false, err
	}
	err = remote.UploadDir(ctx, box, local, path.Join(dir, filepath.Base(local)), remote.SkipVCS)
	return err == nil, uiError(err)
}

// Download asks where to save p and copies it there: a file as a file, a
// directory into a folder the user picks. It returns the local path, empty
// when the user cancelled.
func (s *FileService) Download(ctx context.Context, sandboxID, p string, isDir bool) (string, error) {
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return "", err
	}
	if isDir {
		parent, err := s.dialogs.OpenDirectory("Download " + path.Base(p) + " into…")
		if err != nil || parent == "" {
			return "", err
		}
		local := filepath.Join(parent, path.Base(p))
		return local, uiError(remote.DownloadDir(ctx, box, p, local))
	}
	local, err := s.dialogs.SaveFile("Save "+path.Base(p), path.Base(p))
	if err != nil || local == "" {
		return "", err
	}
	return local, uiError(remote.DownloadFile(ctx, box, p, local))
}

func (s *FileService) run(ctx context.Context, sandboxID string, argv ...string) error {
	box, err := s.hub.Sandbox(ctx, sandboxID)
	if err != nil {
		return err
	}
	_, err = box.Command(argv[0], argv[1:]...).Output(ctx)
	var exitErr *sandbox.ExitError
	if errors.As(err, &exitErr) {
		return remote.ExitErr(argv[0], exitErr.ProcessExit, exitErr.Stderr)
	}
	return uiError(err)
}
