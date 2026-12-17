package sbx

import (
	"context"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

// LabelApp marks every sandbox an example creates with the example's name,
// so `reap -label sdk-examples/app=<name>` can clean up after any of them.
const LabelApp = "sdk-examples/app"

// AppLabels returns the labels that identify sandboxes created by app.
func AppLabels(app string) sandbox.SpecOption {
	return sandbox.WithSpecLabels(map[string]string{LabelApp: app})
}

// cleanupTimeout bounds a deletion that runs after the caller's context ended.
const cleanupTimeout = 30 * time.Second

// Delete deletes box even when ctx is already cancelled (Ctrl-C is the most
// common reason to clean up), bounded by cleanupTimeout.
func Delete(ctx context.Context, box *sandbox.Sandbox) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	return box.Delete(ctx)
}

// Ephemeral creates a sandbox labelled for app and returns it with a cleanup
// function that deletes it; call the cleanup with defer.
func Ephemeral(ctx context.Context, c *sandbox.Client, app, name string, opts ...sandbox.CreateOption) (*sandbox.Sandbox, func(), error) {
	opts = append([]sandbox.CreateOption{AppLabels(app), sandbox.WithCreateDisplayName(name)}, opts...)
	box, err := c.Sandboxes.Create(ctx, opts...)
	if err != nil {
		return nil, func() {}, err
	}
	return box, func() { _ = Delete(ctx, box) }, nil
}
