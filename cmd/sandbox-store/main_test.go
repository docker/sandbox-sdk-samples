package main

import (
	"strings"
	"testing"
)

func cleanCredentialEnvironment(t *testing.T, set map[string]string) {
	t.Helper()
	for _, name := range []string{
		"DOCKER_API_USERNAME",
		"DOCKER_API_PAT",
		"DOCKER_API_TOKEN",
		"DOCKER_API_BASE_URL",
		"DOCKER_HUB_LOGIN_URL",
	} {
		t.Setenv(name, set[name])
	}
}

func TestCloudTargetWithoutCredentialsPointsToSettingsAndVariables(t *testing.T) {
	cleanCredentialEnvironment(t, nil)

	got := cloudTarget()

	if got.client != nil || got.err == nil {
		t.Fatalf("cloudTarget() = %+v, want an error and no client", got)
	}
	for _, want := range []string{"Settings", "DOCKER_API_USERNAME", "DOCKER_API_PAT"} {
		if !strings.Contains(got.err.Error(), want) {
			t.Errorf("error %q does not mention %s", got.err, want)
		}
	}
}

func TestCloudTargetCredentials(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"username and PAT", map[string]string{"DOCKER_API_USERNAME": "user", "DOCKER_API_PAT": "pat"}, ""},
		{"static token", map[string]string{"DOCKER_API_TOKEN": "token"}, ""},
		{"token wins over username and PAT", map[string]string{"DOCKER_API_TOKEN": "token", "DOCKER_API_USERNAME": "user"}, ""},
		{"username without PAT", map[string]string{"DOCKER_API_USERNAME": "user"}, "DOCKER_API_PAT"},
		{"PAT without username", map[string]string{"DOCKER_API_PAT": "pat"}, "DOCKER_API_USERNAME"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cleanCredentialEnvironment(t, tt.env)

			got := cloudTarget()

			if tt.wantErr == "" {
				if got.err != nil || got.client == nil {
					t.Fatalf("cloudTarget() = %+v, want a client", got)
				}
				return
			}
			if got.err == nil || !strings.Contains(got.err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to name %s", got.err, tt.wantErr)
			}
		})
	}
}
