package arena

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	sandbox "github.com/docker/sandbox-sdk/go"
	"golang.org/x/sync/errgroup"
)

// requiredActions are the deployment features a race needs.
var requiredActions = []string{"sandbox.create", "sandbox.delete", "kit.resolve", "process.start", "process.interact", "process.signal", "process.exec"}

// Preflight is what the deployment and the account allow before any sandbox is created.
type Preflight struct {
	Connected      bool             `json:"connected"`
	Error          string           `json:"error,omitempty"`
	MissingActions []string         `json:"missingActions"`
	Agents         []AgentReadiness `json:"agents"`
}

// AgentReadiness says whether an agent can run: its kit resolves and a credential it declares has a default secret.
type AgentReadiness struct {
	AgentID      string             `json:"agentId"`
	Ready        bool               `json:"ready"`
	KitVersion   string             `json:"kitVersion"`
	Capabilities []string           `json:"capabilities"`
	Credentials  []CredentialStatus `json:"credentials"`
	Problem      string             `json:"problem,omitempty"`
}

// CredentialStatus is one credential a kit declares and whether the account has a default secret for it.
type CredentialStatus struct {
	Service string `json:"service"`
	Bound   bool   `json:"bound"`
}

// RunPreflight checks the deployment's features, then resolves each agent's kit and looks up the
// default secrets of the credentials it declares, without creating anything.
func RunPreflight(ctx context.Context, client *sandbox.Client) Preflight {
	features, err := client.Features.Get(ctx)
	if err != nil {
		return Preflight{Error: describeError(err)}
	}
	pf := Preflight{Connected: true}
	for _, action := range requiredActions {
		if !features.Actions[action].Served {
			pf.MissingActions = append(pf.MissingActions, action)
		}
	}

	var unique []string
	for _, agent := range Catalog() {
		if !slices.Contains(unique, agent.Kit) {
			unique = append(unique, agent.Kit)
		}
	}
	resolved := make([]kitReadiness, len(unique))
	var g errgroup.Group
	for i, kit := range unique {
		g.Go(func() error {
			resolved[i] = resolveKit(ctx, client, kit)
			return nil
		})
	}
	_ = g.Wait()

	for _, agent := range Catalog() {
		k := resolved[slices.Index(unique, agent.Kit)]
		r := AgentReadiness{AgentID: agent.ID, KitVersion: k.version, Capabilities: k.capabilities, Credentials: k.credentials, Problem: k.problem}
		for _, c := range k.credentials {
			r.Ready = r.Ready || c.Bound
		}
		if k.problem == "" && !r.Ready {
			r.Problem = "no default secret for " + serviceList(k.credentials) + " — run `sbx secret set -g " + firstService(k.credentials) + "`"
		}
		pf.Agents = append(pf.Agents, r)
	}
	return pf
}

type kitReadiness struct {
	version      string
	capabilities []string
	credentials  []CredentialStatus
	problem      string
}

func resolveKit(ctx context.Context, client *sandbox.Client, kit string) kitReadiness {
	comp, err := client.Kits.Resolve(ctx, sandbox.NewSpec(sandbox.WithSpecKit(kit)))
	if err != nil {
		return kitReadiness{problem: "kit does not resolve: " + describeError(err)}
	}
	var r kitReadiness
	for _, k := range comp.Kits {
		if k.Kind == sandbox.KitKindWorkload {
			r.version = k.Version
		}
	}
	for _, c := range comp.Capabilities {
		if c.Binding != nil && c.Binding.ServiceType != "" {
			_, err := client.Secrets.Default(ctx, c.Binding.ServiceType)
			r.credentials = append(r.credentials, CredentialStatus{Service: c.Binding.ServiceType, Bound: err == nil})
			continue
		}
		r.capabilities = append(r.capabilities, capabilityName(c.Type))
	}
	sort.Strings(r.capabilities)
	return r
}

// capabilityName shortens `com.docker.sandbox/agent-sessions@1` to `agent-sessions`.
func capabilityName(t string) string {
	if i := strings.LastIndexByte(t, '/'); i >= 0 {
		t = t[i+1:]
	}
	if i := strings.IndexByte(t, '@'); i >= 0 {
		t = t[:i]
	}
	return t
}

func serviceList(cs []CredentialStatus) string {
	var names []string
	for _, c := range cs {
		names = append(names, c.Service)
	}
	return strings.Join(names, ", ")
}

func firstService(cs []CredentialStatus) string {
	if len(cs) == 0 {
		return "<service>"
	}
	return cs[0].Service
}

// describeError turns an SDK error into one line for a person, naming the request id when the API answered.
func describeError(err error) string {
	var apiErr *sandbox.Error
	switch {
	case errors.Is(err, sandbox.ErrUnauthenticated):
		return "not signed in — check DOCKER_API_USERNAME and DOCKER_API_PAT (or DOCKER_API_TOKEN); for the local daemon, run `sbx login`"
	case errors.Is(err, sandbox.ErrRateLimited):
		return "rate limited by the API, try again in a moment"
	case errors.As(err, &apiErr) && apiErr.RequestID != "":
		return fmt.Sprintf("%s (request %s)", apiErr.Message, apiErr.RequestID)
	}
	return err.Error()
}
