package sbx

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// launchCompat bridges a wire rename the SDK has and a deployment may not
// have yet: answers of POST /v0/kits/resolve name the kits' commands
// `launch` (with `cmd` and `interactive_cmd`) where the SDK reads `commands`
// (with `entrypoint` and `interactive`). Without the bridge, such a
// deployment's kits seem to declare no command at all, and
// Sandbox.KitCommands builds nothing. An answer that already has `commands`
// passes through untouched, so the bridge can stay until every deployment
// speaks the new form, and then be deleted.
type launchCompat struct{ next http.RoundTripper }

func (t launchCompat) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if err != nil || req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/v0/kits/resolve") || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	body = renameLaunch(body)
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return resp, nil
}

// renameLaunch rewrites the old form of a composition into the new one; an
// answer it cannot read or that has `commands` is returned as is.
func renameLaunch(body []byte) []byte {
	var answer map[string]json.RawMessage
	if json.Unmarshal(body, &answer) != nil {
		return body
	}
	launch, hasLaunch := answer["launch"]
	if _, hasCommands := answer["commands"]; hasCommands || !hasLaunch {
		return body
	}
	var commands map[string]json.RawMessage
	if json.Unmarshal(launch, &commands) != nil {
		return body
	}
	for old, renamed := range map[string]string{"cmd": "entrypoint", "interactive_cmd": "interactive"} {
		if v, ok := commands[old]; ok {
			commands[renamed] = v
			delete(commands, old)
		}
	}
	rewritten, err := json.Marshal(commands)
	if err != nil {
		return body
	}
	answer["commands"] = rewritten
	delete(answer, "launch")
	out, err := json.Marshal(answer)
	if err != nil {
		return body
	}
	return out
}

// compatHTTPClient is the HTTP client of cloud clients: the default
// transport behind the bridge. The SDK's own rules (no redirects, its
// timeouts per call) still apply on top of it.
func compatHTTPClient() *http.Client {
	return &http.Client{
		Transport: launchCompat{next: http.DefaultTransport},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
