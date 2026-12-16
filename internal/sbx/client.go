// Package sbx builds a sandbox client from the environment and holds the
// conventions every example shares: labels that identify what an example
// created, and cleanup that survives a cancelled context.
package sbx

import (
	"errors"
	"fmt"
	"os"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// Target is where a client sends its calls.
type Target string

const (
	Cloud Target = "cloud" // the cloud API
	Local Target = "local" // the sandbox daemon on this machine
)

// TargetFromEnv is Local when SBX_SOCKET or SBX_LOCAL is set, else Cloud.
func TargetFromEnv() Target {
	if os.Getenv("SBX_SOCKET") != "" || os.Getenv("SBX_LOCAL") != "" {
		return Local
	}
	return Cloud
}

var errNoCredentials = errors.New("no Docker API credentials: set DOCKER_API_USERNAME and DOCKER_API_PAT (a Docker personal access token), or DOCKER_API_TOKEN; or set SBX_LOCAL=1 or SBX_SOCKET=<path> to use the local sandbox daemon")

// NewClient builds a client for the target the environment names:
//
//	SBX_SOCKET=<path>                       local daemon at that socket
//	SBX_LOCAL=1                             local daemon at its default socket
//	DOCKER_API_USERNAME + DOCKER_API_PAT    cloud API, Docker personal access token
//	DOCKER_API_TOKEN=<token>                cloud API, fixed token
//	(nothing)                               an error naming what to set
//
// The cloud API takes DOCKER_API_TOKEN when it is set, else
// DOCKER_API_USERNAME + DOCKER_API_PAT. DOCKER_API_BASE_URL and
// DOCKER_HUB_LOGIN_URL select another cloud deployment; the API URL defaults
// to production when only the login URL is set.
func NewClient(opts ...sandbox.ClientOption) (*sandbox.Client, error) {
	return NewClientFor(TargetFromEnv(), opts...)
}

// NewClientFor builds a client for target, with the rest of its settings
// (credentials, deployment, socket) from the environment as NewClient
// describes.
func NewClientFor(target Target, opts ...sandbox.ClientOption) (*sandbox.Client, error) {
	switch target {
	case Local:
		localOpts := make([]sandbox.LocalOption, 0, len(opts)+1)
		for _, o := range opts {
			localOpts = append(localOpts, o)
		}
		if socket := os.Getenv("SBX_SOCKET"); socket != "" {
			localOpts = append(localOpts, sandbox.WithLocalSocketPath(socket))
		}
		return sandbox.NewLocalClient(localOpts...)
	case Cloud:
		auth, err := cloudAuthFromEnv()
		if err != nil {
			return nil, err
		}
		cloudOpts := make([]sandbox.CloudOption, 0, len(opts)+2)
		cloudOpts = append(cloudOpts, sandbox.WithCloudHTTPClient(compatHTTPClient()))
		for _, o := range opts {
			cloudOpts = append(cloudOpts, o)
		}
		if api, hub := os.Getenv("DOCKER_API_BASE_URL"), os.Getenv("DOCKER_HUB_LOGIN_URL"); api != "" || hub != "" {
			if api == "" {
				api = "https://public-api.docker.com"
			}
			cloudOpts = append(cloudOpts, sandbox.WithCloudEndpoints(api, hub))
		}
		return sandbox.NewCloudClient(auth, cloudOpts...)
	default:
		return nil, fmt.Errorf("unknown target %q (want %q or %q)", target, Cloud, Local)
	}
}

func cloudAuthFromEnv() (sandbox.Auth, error) {
	token, user, pat := os.Getenv("DOCKER_API_TOKEN"), os.Getenv("DOCKER_API_USERNAME"), os.Getenv("DOCKER_API_PAT")
	switch {
	case token != "":
		return sandbox.TokenAuth(sandbox.StaticToken(token)), nil
	case user != "" && pat != "":
		return sandbox.PATAuth(user, pat), nil
	case user != "":
		return sandbox.Auth{}, errors.New("DOCKER_API_USERNAME is set but DOCKER_API_PAT is not")
	case pat != "":
		return sandbox.Auth{}, errors.New("DOCKER_API_PAT is set but DOCKER_API_USERNAME is not")
	default:
		return sandbox.Auth{}, errNoCredentials
	}
}

// MustClient is NewClient for programs that cannot do anything without one.
func MustClient(opts ...sandbox.ClientOption) *sandbox.Client {
	c, err := NewClient(opts...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: building sandbox client:", err)
		os.Exit(1)
	}
	return c
}
