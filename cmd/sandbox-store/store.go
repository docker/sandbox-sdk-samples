package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

const initialBalance = 12_500

type kit struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Ref         string `json:"ref"`
	Price       int    `json:"price"`
	Local       int    `json:"local"`
	Cloud       int    `json:"cloud"`
}

func (k kit) runPrice(target string) int {
	if target == "cloud" {
		return k.Cloud
	}
	return k.Local
}

type run struct {
	Kit       string    `json:"kit"`
	Target    string    `json:"target"`
	SandboxID string    `json:"sandbox_id"`
	ProcessID string    `json:"process_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type wallet struct {
	Username string          `json:"username"`
	Balance  int             `json:"balance"`
	Owned    map[string]bool `json:"owned"`
	Runs     map[string]run  `json:"runs"`
}

type store struct {
	path    string
	catalog []kit
	kits    map[string]kit
	targets map[string]target

	cloudDefault target

	mu         sync.Mutex
	cloudSaved bool
	wallet     wallet
	busy       map[string]bool
	attached   map[string]bool
	reserved   int
}

var kitID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,19}$`)

func openStore(path, catalogPath string, targets map[string]target) (*store, error) {
	s := &store{
		path: path, kits: make(map[string]kit), targets: targets, cloudDefault: targets["cloud"],
		busy: make(map[string]bool), attached: make(map[string]bool),
		wallet: wallet{Balance: initialBalance, Owned: make(map[string]bool), Runs: make(map[string]run)},
	}
	data, err := os.ReadFile(catalogPath)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.catalog); err != nil {
		return nil, fmt.Errorf("read catalog: %w", err)
	}
	if len(s.catalog) == 0 {
		return nil, errors.New("the Docker Kit catalog is empty")
	}
	for _, k := range s.catalog {
		if !kitID.MatchString(k.ID) || k.Name == "" || k.Ref == "" || k.Price < 1 || k.Local < 1 || k.Cloud <= k.Local {
			return nil, fmt.Errorf("invalid catalog entry %q", k.ID)
		}
		if _, exists := s.kits[k.ID]; exists {
			return nil, fmt.Errorf("duplicate kit %q", k.ID)
		}
		s.kits[k.ID] = k
	}

	data, err = os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(data, &s.wallet); err != nil {
			return nil, fmt.Errorf("read wallet: %w", err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if s.wallet.Owned == nil || s.wallet.Runs == nil || s.wallet.Balance < 0 {
		return nil, errors.New("wallet file is incomplete")
	}
	for _, r := range s.wallet.Runs {
		if _, ok := s.kits[r.Kit]; !ok {
			return nil, fmt.Errorf("restore the catalog entry %q to manage its existing sandbox", r.Kit)
		}
	}
	if err := s.loadCloud(); err != nil {
		return nil, err
	}
	if s.wallet.Username == "" {
		if err := s.change(func(next *wallet) { next.Username = randomWhaleName() }); err != nil {
			return nil, fmt.Errorf("save new whale profile: %w", err)
		}
	}
	return s, nil
}

// change holds the previous wallet in memory until its replacement is on disk.
// Callers hold s.mu.
func (s *store) change(update func(*wallet)) error {
	next := s.wallet
	next.Owned = maps.Clone(next.Owned)
	next.Runs = maps.Clone(next.Runs)
	update(&next)
	if err := saveJSON(s.path, next); err != nil {
		return err
	}
	s.wallet = next
	return nil
}

func saveJSON(path string, value any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".store-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(value)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s *store) snapshot(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	targetErrors := make(map[string]string)
	for name, target := range s.targets {
		if target.err != nil {
			targetErrors[name] = target.err.Error()
		}
	}
	view := struct {
		wallet
		Catalog      []kit             `json:"catalog"`
		TargetErrors map[string]string `json:"target_errors"`
		CloudSaved   bool              `json:"cloud_saved"`
	}{s.wallet, s.catalog, targetErrors, s.cloudSaved}
	s.mu.Unlock()
	reply(w, http.StatusOK, view)
}

func (s *store) purchase(w http.ResponseWriter, r *http.Request) {
	k, ok := s.kits[r.PathValue("kit")]
	if !ok {
		replyError(w, http.StatusNotFound, "That kit is no longer on the shelf.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.wallet.Owned[k.ID] {
		if s.wallet.Balance-s.reserved < k.Price {
			replyError(w, http.StatusConflict, "Your wallet is short on Whale Coins.")
			return
		}
		if err := s.change(func(next *wallet) {
			next.Balance -= k.Price
			next.Owned[k.ID] = true
		}); err != nil {
			s.walletError(w, err)
			return
		}
	}
	reply(w, http.StatusOK, map[string]int{"balance": s.wallet.Balance})
}

func (s *store) routeTarget(w http.ResponseWriter, r *http.Request) (kit, string, *sandbox.Client) {
	k, knownKit := s.kits[r.PathValue("kit")]
	name := r.PathValue("target")
	s.mu.Lock()
	t, knownTarget := s.targets[name]
	s.mu.Unlock()
	if !knownKit || !knownTarget {
		replyError(w, http.StatusNotFound, "Unknown kit or execution target.")
		return kit{}, "", nil
	}
	if t.err != nil {
		replyError(w, http.StatusServiceUnavailable, t.err.Error())
		return kit{}, "", nil
	}
	return k, name, t.client
}

func (s *store) launch(w http.ResponseWriter, r *http.Request) {
	k, name, client := s.routeTarget(w, r)
	if client == nil {
		return
	}
	key := k.ID + "/" + name
	cost := k.runPrice(name)
	s.mu.Lock()
	existing, found := s.wallet.Runs[key]
	switch {
	case s.busy[key]:
		s.mu.Unlock()
		replyError(w, http.StatusConflict, "That sandbox already has an operation in progress.")
		return
	case found:
		s.mu.Unlock()
		reply(w, http.StatusOK, existing)
		return
	case !s.wallet.Owned[k.ID]:
		s.mu.Unlock()
		replyError(w, http.StatusConflict, "Buy this kit before launching it.")
		return
	case s.wallet.Balance-s.reserved < cost:
		s.mu.Unlock()
		replyError(w, http.StatusConflict, "Your wallet is short on Whale Coins.")
		return
	}
	s.busy[key] = true
	s.reserved += cost
	defer func() {
		s.mu.Lock()
		delete(s.busy, key)
		s.reserved -= cost
		s.mu.Unlock()
	}()
	s.mu.Unlock()

	ctx, cancel := operationContext(r)
	defer cancel()
	opID := rand.Text()
	box, err := client.Sandboxes.Create(ctx,
		sandbox.WithCreateDisplayName(fmt.Sprintf("store-%s-%s", k.ID, strings.ToLower(opID[:10]))),
		sandbox.WithSpecKit(k.Ref), sandbox.WithIdempotencyKey(opID))
	if err != nil {
		replyError(w, http.StatusBadGateway, err.Error())
		return
	}
	created := run{Kit: k.ID, Target: name, SandboxID: box.ID(), CreatedAt: time.Now().UTC()}
	s.mu.Lock()
	err = s.change(func(next *wallet) {
		next.Balance -= cost
		next.Runs[key] = created
	})
	s.mu.Unlock()
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if cleanupErr := box.Delete(cleanup); cleanupErr != nil {
			log.Printf("release sandbox %s after wallet write failure: %v", box.ID(), cleanupErr)
		}
		s.walletError(w, err)
		return
	}
	reply(w, http.StatusCreated, created)
}

func (s *store) release(w http.ResponseWriter, r *http.Request) {
	k, name, client := s.routeTarget(w, r)
	if client == nil {
		return
	}
	key := k.ID + "/" + name
	s.mu.Lock()
	if s.busy[key] {
		s.mu.Unlock()
		replyError(w, http.StatusConflict, "That sandbox already has an operation in progress.")
		return
	}
	existing, found := s.wallet.Runs[key]
	if !found {
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.busy[key] = true
	s.mu.Unlock()
	defer s.endOperation(key)

	ctx, cancel := operationContext(r)
	defer cancel()
	if err := client.Sandboxes.Delete(ctx, existing.SandboxID); err != nil && !errors.Is(err, sandbox.ErrNotFound) {
		replyError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.mu.Lock()
	err := s.change(func(next *wallet) { delete(next.Runs, key) })
	s.mu.Unlock()
	if err != nil {
		s.walletError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *store) endOperation(key string) {
	s.mu.Lock()
	delete(s.busy, key)
	s.mu.Unlock()
}

func (s *store) walletError(w http.ResponseWriter, err error) {
	log.Printf("save wallet: %v", err)
	replyError(w, http.StatusInternalServerError, "The wallet could not be saved. Check the store server log.")
}
