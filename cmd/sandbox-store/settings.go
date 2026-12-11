package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	sandbox "github.com/docker/sandbox-sdk/go"
)

func randomWhaleName() string {
	adjectives := [...]string{"Brisk", "Curious", "Deepwater", "Drifting", "Gentle", "Moonlit", "Pacific", "Swift"}
	whales := [...]string{"Beluga", "Blue Whale", "Bowhead", "Gray Whale", "Humpback", "Narwhal", "Orca", "Sperm Whale"}
	return fmt.Sprintf("%s %s %02d", adjectives[rand.IntN(len(adjectives))], whales[rand.IntN(len(whales))], rand.IntN(100))
}

func readSettings(w http.ResponseWriter, r *http.Request, dest any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	if err != nil || json.Unmarshal(body, dest) != nil {
		replyError(w, http.StatusBadRequest, "Send a valid settings form.")
		return false
	}
	return true
}

func (s *store) updateProfile(w http.ResponseWriter, r *http.Request) {
	var profile struct {
		Username string `json:"username"`
	}
	if !readSettings(w, r, &profile) {
		return
	}
	name := strings.TrimSpace(profile.Username)
	if name == "" || utf8.RuneCountInString(name) > 40 || strings.ContainsFunc(name, unicode.IsControl) {
		replyError(w, http.StatusBadRequest, "Enter a whale username between 1 and 40 characters.")
		return
	}
	s.mu.Lock()
	err := s.change(func(next *wallet) { next.Username = name })
	s.mu.Unlock()
	if err != nil {
		s.walletError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type cloudCredentials struct {
	Method   string `json:"method"`
	Username string `json:"username,omitempty"`
	Secret   string `json:"secret"`
}

func (c cloudCredentials) target() target {
	if c.Secret == "" || strings.ContainsFunc(c.Secret, unicode.IsSpace) {
		return target{err: errors.New("Enter a valid Docker API token or personal access token.")}
	}
	switch c.Method {
	case "token":
		return newCloudTarget(sandbox.TokenAuth(sandbox.StaticToken(c.Secret)))
	case "pat":
		if c.Username == "" {
			return target{err: errors.New("Enter your Docker username.")}
		}
		return newCloudTarget(sandbox.PATAuth(c.Username, c.Secret))
	default:
		return target{err: errors.New("Choose a Docker Cloud authentication method.")}
	}
}

func (s *store) loadCloud() error {
	raw, err := os.ReadFile(s.path + ".cloud")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read saved Cloud credentials: %w", err)
	}
	var saved cloudCredentials
	if json.Unmarshal(raw, &saved) != nil {
		return errors.New("the saved Cloud credentials file is invalid")
	}
	s.targets["cloud"] = saved.target()
	s.cloudSaved = true
	return nil
}

func (s *store) updateCloud(w http.ResponseWriter, r *http.Request) {
	var credentials cloudCredentials
	if !readSettings(w, r, &credentials) {
		return
	}
	credentials.Username = strings.TrimSpace(credentials.Username)
	credentials.Secret = strings.TrimSpace(credentials.Secret)
	candidate := credentials.target()
	if candidate.err != nil {
		replyError(w, http.StatusBadRequest, candidate.err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if _, err := candidate.client.Features.Get(ctx); err != nil {
		replyError(w, http.StatusBadGateway, "Docker Cloud could not verify these credentials. Check the token and your account’s Sandboxes Cloud access.")
		return
	}

	s.mu.Lock()
	err := saveJSON(s.path+".cloud", credentials)
	if err == nil {
		s.targets["cloud"] = candidate
		s.cloudSaved = true
	}
	s.mu.Unlock()
	if err != nil {
		log.Printf("save Cloud credentials: %v", err)
		replyError(w, http.StatusInternalServerError, "The Cloud credentials could not be saved.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *store) removeCloud(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	err := os.Remove(s.path + ".cloud")
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		s.targets["cloud"] = s.cloudDefault
		s.cloudSaved = false
		err = nil
	}
	s.mu.Unlock()
	if err != nil {
		log.Printf("remove Cloud credentials: %v", err)
		replyError(w, http.StatusInternalServerError, "The Cloud credentials could not be removed.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
