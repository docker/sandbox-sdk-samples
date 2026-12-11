package workbench

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Project is a GitHub repository the person works on. Sessions clone it into their sandbox;
// a local checkout, when known, is where a session's changes can be applied.
type Project struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Repo    string    `json:"repo"`           // owner/name
	Ref     string    `json:"ref,omitempty"`  // branch, tag or commit; the default branch when empty
	Path    string    `json:"path,omitempty"` // local checkout
	AddedAt time.Time `json:"addedAt"`
}

// SessionRecord is what outlives the app about a session: enough to find its sandbox and
// reload its conversation.
type SessionRecord struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"projectId"`
	AgentID      string    `json:"agentId"`
	Target       string    `json:"target"` // where its sandbox runs: cloud or local
	Title        string    `json:"title"`
	SandboxID    string    `json:"sandboxId,omitempty"`
	ACPSessionID string    `json:"acpSessionId,omitempty"`
	Baseline     string    `json:"baseline,omitempty"` // the commit the diff is taken against
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type storeState struct {
	Projects []Project       `json:"projects"`
	Sessions []SessionRecord `json:"sessions"`
}

// Store keeps projects, sessions and transcripts in a directory, as JSON files.
type Store struct {
	dir string

	mu sync.Mutex
	st storeState
}

// OpenStore reads the store in dir, creating it when it does not exist.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "transcripts"), 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	data, err := os.ReadFile(s.statePath())
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(data, &s.st); err != nil {
		return nil, fmt.Errorf("read %s: %w", s.statePath(), err)
	}
	return s, nil
}

// DefaultStoreDir is where the app keeps its store.
func DefaultStoreDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sandboxes-workbench"), nil
}

// Projects lists the projects in the order they were added.
func (s *Store) Projects() []Project {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.st.Projects)
}

// Project finds a project.
func (s *Store) Project(id string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.st.Projects {
		if p.ID == id {
			return p, nil
		}
	}
	return Project{}, fmt.Errorf("no project %s", id)
}

// AddProject adds a project, or returns the one with the same repository and ref.
func (s *Store) AddProject(p Project) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.st.Projects {
		if strings.EqualFold(existing.Repo, p.Repo) && existing.Ref == p.Ref {
			return existing, nil
		}
	}
	p.ID, p.AddedAt = newID(), time.Now()
	if p.Name == "" {
		p.Name = p.Repo[strings.LastIndexByte(p.Repo, '/')+1:]
	}
	s.st.Projects = append(s.st.Projects, p)
	return p, s.saveLocked()
}

// RemoveProject forgets a project and its sessions, and returns those sessions.
func (s *Store) RemoveProject(id string) ([]SessionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Projects = slices.DeleteFunc(s.st.Projects, func(p Project) bool { return p.ID == id })
	var removed []SessionRecord
	s.st.Sessions = slices.DeleteFunc(s.st.Sessions, func(r SessionRecord) bool {
		if r.ProjectID == id {
			removed = append(removed, r)
			return true
		}
		return false
	})
	for _, r := range removed {
		_ = os.Remove(s.transcriptPath(r.ID))
	}
	return removed, s.saveLocked()
}

// Sessions lists every session, newest first.
func (s *Store) Sessions() []SessionRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.st.Sessions)
	slices.SortStableFunc(out, func(a, b SessionRecord) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

// Session finds a session.
func (s *Store) Session(id string) (SessionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.st.Sessions {
		if r.ID == id {
			return r, nil
		}
	}
	return SessionRecord{}, fmt.Errorf("no session %s", id)
}

// PutSession adds or replaces a session.
func (s *Store) PutSession(r SessionRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.UpdatedAt = time.Now()
	if i := slices.IndexFunc(s.st.Sessions, func(x SessionRecord) bool { return x.ID == r.ID }); i >= 0 {
		s.st.Sessions[i] = r
	} else {
		s.st.Sessions = append(s.st.Sessions, r)
	}
	return s.saveLocked()
}

// DeleteSession forgets a session and its transcript.
func (s *Store) DeleteSession(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Sessions = slices.DeleteFunc(s.st.Sessions, func(r SessionRecord) bool { return r.ID == id })
	_ = os.Remove(s.transcriptPath(id))
	return s.saveLocked()
}

// SaveTranscript keeps a session's items, to show them when its sandbox is gone.
func (s *Store) SaveTranscript(id string, items []Item) error {
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.transcriptPath(id), data)
}

// Transcript reads a session's saved items; none is not an error.
func (s *Store) Transcript(id string) ([]Item, error) {
	data, err := os.ReadFile(s.transcriptPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []Item
	return items, json.Unmarshal(data, &items)
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.statePath(), data)
}

func (s *Store) statePath() string { return filepath.Join(s.dir, "state.json") }

func (s *Store) transcriptPath(id string) string {
	return filepath.Join(s.dir, "transcripts", id+".json")
}

// writeFileAtomic replaces path, so a crash never leaves it half written.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
