package services

import (
	"context"
	"errors"

	sandbox "github.com/docker/sandbox-sdk/go"
)

type CapabilityView struct {
	Type         string `json:"type"`
	DeclaredBy   string `json:"declared_by"`
	Optional     bool   `json:"optional"`
	NeedsBinding bool   `json:"needs_binding"`
	Service      string `json:"service,omitempty"`
	// DefaultSecret names the secret a create binds automatically to this
	// credential, empty when the account has none for the service.
	DefaultSecret string `json:"default_secret,omitempty"`
}

type KitPreview struct {
	Kits         []KitView        `json:"kits"`
	Capabilities []CapabilityView `json:"capabilities"`
	Warnings     []string         `json:"warnings"`
	Launch       []string         `json:"launch"`
	User         string           `json:"user"`
	WorkingDir   string           `json:"working_dir"`
}

// KitService previews kit compositions without creating anything.
type KitService struct{ hub *Hub }

func NewKitService(hub *Hub) *KitService { return &KitService{hub: hub} }

func (s *KitService) Preview(ctx context.Context, kits []KitSpec) (KitPreview, error) {
	client, err := s.hub.Client()
	if err != nil {
		return KitPreview{}, err
	}
	comp, err := client.Kits.Resolve(ctx, specOf(kits))
	if err != nil {
		return KitPreview{}, uiError(err)
	}
	p := KitPreview{
		Kits: []KitView{}, Capabilities: []CapabilityView{}, Warnings: []string{},
		Launch: comp.Commands.Entrypoint, User: comp.Commands.User, WorkingDir: comp.Commands.WorkingDir,
	}
	for _, k := range comp.Kits {
		p.Kits = append(p.Kits, KitView{Name: k.Name, Kind: string(k.Kind), Ref: k.Ref})
	}
	for _, c := range comp.Capabilities {
		v := CapabilityView{Type: c.Type, DeclaredBy: c.DeclaredBy, Optional: c.Optional, NeedsBinding: c.Support == sandbox.CapabilitySupportNeedsBinding}
		if c.Binding != nil && c.Binding.ServiceType != "" {
			v.Service = c.Binding.ServiceType
			secret, err := client.Secrets.Default(ctx, v.Service)
			switch {
			case err == nil:
				v.DefaultSecret = secret.Info().DisplayName
			case !errors.Is(err, sandbox.ErrNotFound):
				return KitPreview{}, uiError(err)
			}
		}
		p.Capabilities = append(p.Capabilities, v)
	}
	for _, w := range comp.Warnings {
		p.Warnings = append(p.Warnings, w.Code+": "+w.Message)
	}
	return p, nil
}
