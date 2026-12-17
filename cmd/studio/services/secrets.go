package services

import (
	"context"
	"errors"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

type SecretView struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	Service   string    `json:"service"`
	Default   bool      `json:"default"`
	SandboxID string    `json:"sandbox_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SecretService manages the account's stored secrets. Material goes in and
// never comes back out: the API does not return it.
type SecretService struct{ hub *Hub }

func NewSecretService(hub *Hub) *SecretService { return &SecretService{hub: hub} }

func (s *SecretService) List(ctx context.Context) ([]SecretView, error) {
	client, err := s.hub.Client()
	if err != nil {
		return nil, err
	}
	views := []SecretView{}
	for sec, err := range client.Secrets.List(ctx, sandbox.ListSecretsOptions{OrderBy: sandbox.SecretOrderCreatedAtDesc}) {
		if err != nil {
			return nil, uiError(err)
		}
		views = append(views, secretView(sec.Info()))
	}
	return views, nil
}

// SetDefault writes the default token of a service, the one sandboxes get
// automatically, as `sbx secret set` does.
func (s *SecretService) SetDefault(ctx context.Context, service, token string) (SecretView, error) {
	if service == "" || token == "" {
		return SecretView{}, errors.New("a service and a token are required")
	}
	client, err := s.hub.Client()
	if err != nil {
		return SecretView{}, err
	}
	sec, err := client.Secrets.SetDefault(ctx, sandbox.TokenMaterial(service, token))
	if err != nil {
		return SecretView{}, uiError(err)
	}
	return secretView(sec.Info()), nil
}

// CreateNamed creates a named token secret, bound only when a sandbox asks
// for it by id.
func (s *SecretService) CreateNamed(ctx context.Context, name, service, token string) (SecretView, error) {
	if name == "" || service == "" || token == "" {
		return SecretView{}, errors.New("a name, a service and a token are required")
	}
	client, err := s.hub.Client()
	if err != nil {
		return SecretView{}, err
	}
	sec, err := client.Secrets.Create(ctx, name, sandbox.TokenMaterial(service, token))
	if err != nil {
		return SecretView{}, uiError(err)
	}
	return secretView(sec.Info()), nil
}

func (s *SecretService) Delete(ctx context.Context, id string) error {
	client, err := s.hub.Client()
	if err != nil {
		return err
	}
	return uiError(client.Secrets.Delete(ctx, id))
}

func secretView(info sandbox.SecretInfo) SecretView {
	return SecretView{
		ID: info.ID, Name: info.DisplayName, Type: string(info.Type), Service: info.ServiceType,
		Default: info.Default, SandboxID: info.SandboxID, CreatedAt: info.CreatedAt, UpdatedAt: info.UpdatedAt,
	}
}
