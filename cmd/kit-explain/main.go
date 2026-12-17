// kit-explain previews what a set of kits composes into, without creating
// anything: the kits, the capabilities they declare, the credentials they
// need (and whether your account has a default secret that would be bound
// automatically), the warnings and the launch command.
//
//	kit-explain                                   # the deployment's default workload
//	kit-explain docker.io/sbx/shell:latest docker.io/sbx/github-clone:latest,repo=octocat/Hello-World
//
// Each argument is a kit reference optionally followed by ,key=value args.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	sandbox "github.com/docker/sandbox-sdk/go"

	"github.com/docker/sandbox-sdk-samples/internal/cli"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
)

var (
	title = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39")).MarginTop(1)
	dim   = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	ok    = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	warn  = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
)

func main() {
	flag.Parse()
	cli.Main(func(ctx context.Context) error {
		spec, err := parseSpec(flag.Args())
		if err != nil {
			return err
		}
		client, err := sbx.NewClient()
		if err != nil {
			return err
		}
		comp, err := client.Kits.Resolve(ctx, spec)
		if err != nil {
			return err
		}
		render(ctx, client, comp)
		return nil
	})
}

func parseSpec(args []string) (sandbox.SandboxSpec, error) {
	opts := make([]sandbox.SpecOption, 0, len(args))
	for _, arg := range args {
		parts := strings.Split(arg, ",")
		kitArgs := map[string]string{}
		for _, kv := range parts[1:] {
			k, v, found := strings.Cut(kv, "=")
			if !found {
				return sandbox.SandboxSpec{}, fmt.Errorf("kit %s: want key=value, got %q", parts[0], kv)
			}
			kitArgs[k] = v
		}
		opts = append(opts, sandbox.WithSpecKitArgs(parts[0], kitArgs))
	}
	return sandbox.NewSpec(opts...), nil
}

func render(ctx context.Context, client *sandbox.Client, comp sandbox.KitComposition) {
	fmt.Println(title.Render("Kits"))
	for _, k := range comp.Kits {
		fmt.Printf("  %-8s %s %s %s\n", k.Kind, k.Name, dim.Render(k.Version), dim.Render(k.Ref))
	}

	fmt.Println(title.Render("Capabilities"))
	for _, c := range comp.Capabilities {
		status := ok.Render("provided")
		if c.Support == sandbox.CapabilitySupportNeedsBinding {
			status = warn.Render("needs binding")
		}
		opt := ""
		if c.Optional {
			opt = dim.Render(" (optional)")
		}
		fmt.Printf("  %s %s%s %s\n", status, c.Type, opt, dim.Render("from "+c.DeclaredBy))
		if c.Binding != nil && c.Binding.ServiceType != "" {
			fmt.Printf("      %s\n", credentialLine(ctx, client, c.Binding))
		}
	}

	if len(comp.Warnings) > 0 {
		fmt.Println(title.Render("Warnings"))
		for _, w := range comp.Warnings {
			fmt.Printf("  %s %s %s\n", warn.Render(w.Code), w.Message, dim.Render(w.KitRef))
		}
	}

	l := comp.Commands
	fmt.Println(title.Render("Commands"))
	fmt.Printf("  user %s, in %s\n", l.User, l.WorkingDir)
	fmt.Printf("  entrypoint      %q\n", l.Entrypoint)
	if len(l.Interactive) > 0 {
		fmt.Printf("  interactive     %q\n", l.Interactive)
	}
	if l.Sessions != nil && len(l.Sessions.Prompt) > 0 {
		fmt.Printf("  session prompt  %q\n", l.Sessions.Prompt)
	}
}

// credentialLine says what a create would bind to a credential the kits
// declare, by the SDK's automatic binding rule: the service's default secret.
func credentialLine(ctx context.Context, client *sandbox.Client, b *sandbox.KitCapabilityBinding) string {
	secret, err := client.Secrets.Default(ctx, b.ServiceType)
	switch {
	case err == nil:
		return ok.Render("✓ ") + fmt.Sprintf("service %s: your default secret %s is bound automatically", b.ServiceType, secret)
	case errors.Is(err, sandbox.ErrNotFound):
		return warn.Render("✗ ") + fmt.Sprintf("service %s: no default secret; run `sbx secret set %s` or pass one with WithCredential", b.ServiceType, b.ServiceType)
	default:
		return warn.Render("? ") + fmt.Sprintf("service %s: %v", b.ServiceType, err)
	}
}
