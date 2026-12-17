package workbench

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/docker/sandbox-sdk-samples/internal/sbx"
	sandbox "github.com/docker/sandbox-sdk/go"
)

// Status is where a session is.
type Status string

const (
	StatusIdle         Status = "idle"         // not connected; opening it reconnects
	StatusProvisioning Status = "provisioning" // creating its sandbox
	StatusCloning      Status = "cloning"      // waiting for the repository
	StatusConnecting   Status = "connecting"   // starting the agent
	StatusReady        Status = "ready"
	StatusWorking      Status = "working"
	StatusDisconnected Status = "disconnected" // lost the agent; it can reconnect
	StatusFailed       Status = "failed"
	StatusGone         Status = "gone" // its sandbox no longer exists
)

// State is a session as the person sees it, apart from its transcript.
type State struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	AgentID   string    `json:"agentId"`
	Target    string    `json:"target"`
	Title     string    `json:"title"`
	SandboxID string    `json:"sandboxId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`

	Status   Status   `json:"status"`
	Error    string   `json:"error,omitempty"`
	Adapter  string   `json:"adapter,omitempty"` // the ACP agent's name and version
	Steering Steering `json:"steering"`
	Working  int      `json:"working"` // prompts in flight

	Modes    []Choice       `json:"modes"`
	Mode     string         `json:"mode,omitempty"`
	Options  []ConfigOption `json:"options"`
	Commands []SlashCommand `json:"commands"`
	Usage    Usage          `json:"usage"`
}

// Choice is one value of a mode or option.
type Choice struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
}

// ConfigOption is a setting the agent offers, such as its model or reasoning effort.
type ConfigOption struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Category    string   `json:"category,omitempty"` // mode, model, thought_level, ...
	Type        string   `json:"type"`               // select or boolean
	Value       string   `json:"value"`
	Choices     []Choice `json:"choices"`
}

// SlashCommand is a command the agent accepts as a prompt starting with a slash.
type SlashCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Hint        string `json:"hint,omitempty"`
}

// Usage is how much of its context the agent used, and what it cost.
type Usage struct {
	Used     int64   `json:"used"`
	Size     int64   `json:"size"`
	Cost     float64 `json:"cost"`
	Currency string  `json:"currency,omitempty"`
}

// Observer is told about every change of a session. Calls come from many goroutines.
type Observer interface {
	SessionChanged(State)
	ItemsChanged(sessionID string, items []Item)
	TranscriptReset(sessionID string, items []Item)
}

const (
	sandboxTimeout = 2 * time.Hour
	closeGrace     = 3 * time.Second
)

// Session is one agent working on one project, in a sandbox of its own.
type Session struct {
	agent   Agent
	project Project
	client  *sandbox.Client
	store   *Store
	obs     Observer

	mu      sync.Mutex
	rec     SessionRecord
	st      State
	tr      *Transcript
	conn    *connection
	answers map[string]chan string // permission item → the chosen option
	busy    bool                   // provisioning or connecting
}

// connection is a running ACP adapter in the sandbox.
type connection struct {
	box     *sandbox.Sandbox
	process *sandbox.Process
	attach  *sandbox.Attachment
	acp     *acp.ClientSideConnection
	id      acp.SessionId
	ctx     context.Context
	cancel  context.CancelFunc
	closing bool
}

func newSession(rec SessionRecord, agent Agent, project Project, client *sandbox.Client, store *Store, obs Observer) *Session {
	s := &Session{agent: agent, project: project, client: client, store: store, obs: obs, rec: rec, tr: NewTranscript(), answers: map[string]chan string{}}
	s.st = State{
		ID: rec.ID, ProjectID: rec.ProjectID, AgentID: rec.AgentID, Target: rec.Target, Title: rec.Title,
		SandboxID: rec.SandboxID, CreatedAt: rec.CreatedAt, Status: StatusIdle, Steering: agent.Steering,
		Modes: []Choice{}, Options: []ConfigOption{}, Commands: []SlashCommand{},
	}
	if items, err := store.Transcript(rec.ID); err == nil {
		for _, it := range items {
			s.tr.put(it)
		}
		s.tr.seq = len(items) + 1
	}
	return s
}

// State is a copy of the session's state.
func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateLocked()
}

func (s *Session) stateLocked() State {
	st := s.st
	st.Modes = append([]Choice(nil), st.Modes...)
	st.Options = append([]ConfigOption(nil), st.Options...)
	st.Commands = append([]SlashCommand(nil), st.Commands...)
	return st
}

// Items is the session's transcript.
func (s *Session) Items() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tr.Items()
}

// update changes the state under the lock, then tells the observer.
func (s *Session) update(change func(st *State)) {
	s.mu.Lock()
	change(&s.st)
	st := s.stateLocked()
	s.mu.Unlock()
	s.obs.SessionChanged(st)
}

func (s *Session) emitItems(items ...Item) {
	if len(items) > 0 {
		s.obs.ItemsChanged(s.rec.ID, items)
	}
}

func (s *Session) fail(err error) {
	s.update(func(st *State) { st.Status, st.Error, st.Working = StatusFailed, describe(err), 0 })
}

// start creates the sandbox, waits for the clone and connects the agent.
func (s *Session) start(ctx context.Context, target sbx.Target) {
	if !s.claim() {
		return
	}
	defer s.release()
	s.update(func(st *State) { st.Status, st.Error = StatusProvisioning, "" })
	opts := kitOptions(s.agent, s.project, target)
	if target != sbx.Local {
		opts = append(opts,
			sandbox.WithCreateDisplayName("workbench-"+s.rec.ID),
			sbx.AppLabels("workbench"),
			sandbox.WithSpecLabels(map[string]string{"workbench-session": s.rec.ID, "workbench-agent": s.agent.ID}))
	}
	if f, err := s.client.Features.Get(ctx); err == nil && slices.Contains(f.Actions["sandbox.create"].Inputs, "on_timeout") {
		opts = append(opts, sandbox.WithSpecTimeout(sandboxTimeout), sandbox.WithSpecOnTimeout(sandbox.OnTimeoutStop))
	}
	op, err := s.client.Sandboxes.BeginCreate(ctx, opts...)
	if err != nil {
		s.fail(fmt.Errorf("create the sandbox: %w", err))
		return
	}
	s.mu.Lock()
	s.rec.SandboxID = op.ResourceID()
	rec := s.rec
	s.mu.Unlock()
	_ = s.store.PutSession(rec)
	s.update(func(st *State) { st.SandboxID = rec.SandboxID })

	box, err := op.Wait(ctx)
	if err != nil {
		s.fail(fmt.Errorf("create the sandbox: %w", err))
		return
	}
	s.update(func(st *State) { st.Status = StatusCloning })
	if target == sbx.Local {
		if err := cloneIntoSandbox(ctx, box, s.project); err != nil {
			s.fail(err)
			return
		}
	}
	baseline, err := cloneBaseline(ctx, box)
	if err != nil {
		s.fail(err)
		return
	}
	s.mu.Lock()
	s.rec.Baseline = baseline
	s.mu.Unlock()
	s.connect(ctx, box, false)
}

// resume reconnects to the session's sandbox, starting it if it stopped, and reloads the conversation.
func (s *Session) resume(ctx context.Context) {
	if !s.claim() {
		return
	}
	defer s.release()
	if s.rec.SandboxID == "" {
		s.fail(errors.New("the sandbox was never created"))
		return
	}
	s.update(func(st *State) { st.Status, st.Error = StatusConnecting, "" })
	box, err := s.client.Sandboxes.Get(ctx, s.rec.SandboxID)
	switch {
	case errors.Is(err, sandbox.ErrNotFound):
		s.update(func(st *State) { st.Status, st.Error = StatusGone, "its sandbox was deleted" })
		return
	case err != nil:
		s.fail(err)
		return
	}
	if box.Status() == sandbox.SandboxStatusStopped {
		if err := box.Start(ctx); err != nil {
			s.fail(fmt.Errorf("start the sandbox: %w", err))
			return
		}
	}
	s.connect(ctx, box, s.rec.ACPSessionID != "")
}

// claim makes sure only one start or resume runs at a time.
func (s *Session) claim() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy || s.conn != nil {
		return false
	}
	s.busy = true
	return true
}

func (s *Session) release() {
	s.mu.Lock()
	s.busy = false
	s.mu.Unlock()
}

// connect starts the ACP adapter in the sandbox and opens a session with it: the one recorded
// when reload is set and the agent can load sessions, a new one otherwise.
func (s *Session) connect(ctx context.Context, box *sandbox.Sandbox, reload bool) {
	s.update(func(st *State) { st.Status = StatusConnecting })
	cmd := box.Command(s.agent.Command[0], s.agent.Command[1:]...)
	cmd.Dir = RepoDir
	// The connection outlives the call that opened it.
	cctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	process, err := cmd.Start(cctx, sandbox.WithProcessLabel(s.agent.Name))
	if err != nil {
		cancel()
		s.fail(fmt.Errorf("start %s: %w", s.agent.Command[0], err))
		return
	}
	attach, err := process.Attach(cctx)
	if err != nil {
		cancel()
		s.fail(fmt.Errorf("attach to %s: %w", s.agent.Command[0], err))
		return
	}
	stdout, stderr := attach.Streams()
	go func() { _, _ = io.Copy(io.Discard, stderr) }()

	c := &connection{box: box, process: process, attach: attach, ctx: cctx, cancel: cancel}
	c.acp = acp.NewClientSideConnection(&bridge{s: s}, attach.Stdin(), stdout)
	init, err := c.acp.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo:      &acp.Implementation{Name: "sandboxes-workbench", Version: "1.0.0"},
	})
	if err != nil {
		c.close()
		s.fail(fmt.Errorf("initialize the agent: %w", err))
		return
	}
	s.mu.Lock()
	s.conn = c
	s.st.Adapter = adapterName(init.AgentInfo)
	s.mu.Unlock()

	if reload && init.AgentCapabilities.LoadSession {
		if err := s.load(ctx, c); err == nil {
			go s.watch(c)
			return
		}
		s.emitItems(s.addNotice("warning", "The earlier conversation could not be reloaded; the agent starts afresh."))
	}
	res, err := c.acp.NewSession(ctx, acp.NewSessionRequest{Cwd: RepoDir, McpServers: []acp.McpServer{}})
	if err != nil {
		s.drop(c)
		s.fail(fmt.Errorf("open an agent session: %w", err))
		return
	}
	s.opened(c, res.SessionId, res.Modes, res.ConfigOptions)
	go s.watch(c)
}

// load reopens the recorded session; the agent replays its history as updates before it answers.
func (s *Session) load(ctx context.Context, c *connection) error {
	s.mu.Lock()
	s.tr.Reset()
	s.mu.Unlock()
	s.obs.TranscriptReset(s.rec.ID, nil)
	id := acp.SessionId(s.rec.ACPSessionID)
	res, err := c.acp.LoadSession(ctx, acp.LoadSessionRequest{SessionId: id, Cwd: RepoDir, McpServers: []acp.McpServer{}})
	if err != nil {
		// Show what was saved rather than nothing.
		if saved, _ := s.store.Transcript(s.rec.ID); len(saved) > 0 {
			s.mu.Lock()
			for _, it := range saved {
				s.tr.put(it)
			}
			s.tr.seq = len(saved) + 1
			s.mu.Unlock()
			s.obs.TranscriptReset(s.rec.ID, saved)
		}
		return err
	}
	s.opened(c, id, res.Modes, res.ConfigOptions)
	return nil
}

// opened records the agent session, with the modes and options it offers.
func (s *Session) opened(c *connection, id acp.SessionId, modes *acp.SessionModeState, options []acp.SessionConfigOption) {
	s.mu.Lock()
	c.id = id
	s.rec.ACPSessionID = string(id)
	rec := s.rec
	s.mu.Unlock()
	_ = s.store.PutSession(rec)
	s.update(func(st *State) {
		st.Status = StatusReady
		if modes != nil {
			st.Mode = string(modes.CurrentModeId)
			st.Modes = st.Modes[:0]
			for _, m := range modes.AvailableModes {
				st.Modes = append(st.Modes, Choice{Value: string(m.Id), Name: m.Name, Description: deref(m.Description)})
			}
		}
		if options != nil {
			st.Options = convertOptions(options)
		}
	})
}

// watch notices when the adapter goes away without being closed.
func (s *Session) watch(c *connection) {
	<-c.acp.Done()
	s.mu.Lock()
	if s.conn != c || c.closing {
		s.mu.Unlock()
		return
	}
	s.conn = nil
	c.closing = true
	s.cancelAnswersLocked()
	s.mu.Unlock()
	c.close()
	s.emitItems(s.addNotice("error", "The connection to the agent was lost. Send a message to reconnect."))
	s.update(func(st *State) { st.Status, st.Working = StatusDisconnected, 0 })
	s.save()
}

// Prompt sends a message. While the agent works it is sent anyway, and the agent steers,
// queues or interrupts with it, as its Steering says.
func (s *Session) Prompt(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("the message is empty")
	}
	s.mu.Lock()
	c := s.conn
	if c == nil || c.id == "" {
		s.mu.Unlock()
		return errors.New("the agent is not connected")
	}
	item := s.tr.AddUser(text, s.st.Working > 0)
	s.st.Working++
	s.st.Status = StatusWorking
	if s.rec.Title == "" {
		s.rec.Title = titleFrom(text)
		s.st.Title = s.rec.Title
	}
	rec, st := s.rec, s.stateLocked()
	s.mu.Unlock()
	_ = s.store.PutSession(rec)
	s.emitItems(item)
	s.obs.SessionChanged(st)

	go s.run(c, text)
	return nil
}

// run sends one prompt and records how its turn ended.
func (s *Session) run(c *connection, text string) {
	// Activity keeps the sandbox from stopping at its deadline.
	go func() {
		ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
		defer cancel()
		_ = c.box.RenewTimeout(ctx, sandboxTimeout)
	}()
	res, err := c.acp.Prompt(c.ctx, acp.PromptRequest{SessionId: c.id, Prompt: []acp.ContentBlock{acp.TextBlock(text)}})

	s.mu.Lock()
	var items []Item
	if c.closing || s.conn != c {
		s.mu.Unlock()
		return
	}
	if err != nil || (res.StopReason != acp.StopReasonEndTurn && res.StopReason != "") {
		items = append(items, s.tr.EndTurn(string(res.StopReason), err))
	}
	s.st.Working = max(0, s.st.Working-1)
	if s.st.Working == 0 {
		s.st.Status = StatusReady
	}
	st := s.stateLocked()
	s.mu.Unlock()
	s.emitItems(items...)
	s.obs.SessionChanged(st)
	s.save()
}

// Cancel stops the running turn, and declines what the agent is waiting on.
func (s *Session) Cancel() error {
	s.mu.Lock()
	c := s.conn
	answers := s.cancelAnswersLocked()
	s.mu.Unlock()
	s.emitItems(answers...)
	if c == nil {
		return errors.New("the agent is not connected")
	}
	return c.acp.Cancel(c.ctx, acp.CancelNotification{SessionId: c.id})
}

// SetMode switches the agent's mode.
func (s *Session) SetMode(mode string) error {
	c, err := s.connection()
	if err != nil {
		return err
	}
	if _, err := c.acp.SetSessionMode(c.ctx, acp.SetSessionModeRequest{SessionId: c.id, ModeId: acp.SessionModeId(mode)}); err != nil {
		return err
	}
	s.update(func(st *State) { st.Mode = mode })
	return nil
}

// SetOption changes one of the agent's options; booleans take "true" or "false".
func (s *Session) SetOption(id, value string) error {
	c, err := s.connection()
	if err != nil {
		return err
	}
	req := acp.SetSessionConfigOptionRequest{ValueId: &acp.SetSessionConfigOptionValueId{SessionId: c.id, ConfigId: acp.SessionConfigId(id), Value: acp.SessionConfigValueId(value)}}
	for _, o := range s.State().Options {
		if o.ID == id && o.Type == "boolean" {
			req = acp.SetSessionConfigOptionRequest{Boolean: &acp.SetSessionConfigOptionBoolean{SessionId: c.id, ConfigId: acp.SessionConfigId(id), Type: "boolean", Value: value == "true"}}
		}
	}
	res, err := c.acp.SetSessionConfigOption(c.ctx, req)
	if err != nil {
		return err
	}
	s.update(func(st *State) {
		if res.ConfigOptions != nil {
			st.Options = convertOptions(res.ConfigOptions)
			return
		}
		for i := range st.Options {
			if st.Options[i].ID == id {
				st.Options[i].Value = value
			}
		}
	})
	return nil
}

// Answer gives the option the person chose for a permission request.
func (s *Session) Answer(itemID, optionID string) error {
	s.mu.Lock()
	ch, ok := s.answers[itemID]
	delete(s.answers, itemID)
	s.mu.Unlock()
	if !ok {
		return errors.New("the agent no longer waits for this answer")
	}
	ch <- optionID
	return nil
}

// Diff reads what the session changed since the clone.
func (s *Session) Diff(ctx context.Context) (Diff, error) {
	box, baseline, err := s.sandbox(ctx)
	if err != nil {
		return Diff{}, err
	}
	return readDiff(ctx, box, baseline)
}

// Apply applies what the session changed to the project's local checkout.
func (s *Session) Apply(ctx context.Context) error {
	if s.project.Path == "" {
		return errors.New("the project has no local checkout to apply the changes to")
	}
	box, baseline, err := s.sandbox(ctx)
	if err != nil {
		return err
	}
	return applyToCheckout(ctx, box, baseline, s.project.Path)
}

func (s *Session) sandbox(ctx context.Context) (*sandbox.Sandbox, string, error) {
	s.mu.Lock()
	c, id, baseline := s.conn, s.rec.SandboxID, s.rec.Baseline
	s.mu.Unlock()
	if baseline == "" {
		return nil, "", errors.New("the repository is not cloned yet")
	}
	if c != nil {
		return c.box, baseline, nil
	}
	box, err := s.client.Sandboxes.Get(ctx, id)
	return box, baseline, err
}

// Close stops the adapter and leaves the sandbox, so the session can resume later.
func (s *Session) Close() {
	s.mu.Lock()
	c := s.conn
	s.conn = nil
	if c != nil {
		c.closing = true
	}
	answers := s.cancelAnswersLocked()
	s.mu.Unlock()
	s.emitItems(answers...)
	if c != nil {
		c.close()
	}
	s.save()
	s.update(func(st *State) {
		if st.Status != StatusGone && st.Status != StatusFailed {
			st.Status = StatusIdle
		}
		st.Working = 0
	})
}

// Delete closes the session and deletes its sandbox.
func (s *Session) Delete(ctx context.Context) error {
	s.Close()
	if s.rec.SandboxID == "" {
		return nil
	}
	return s.client.Sandboxes.Delete(ctx, s.rec.SandboxID)
}

func (s *Session) connection() (*connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil || s.conn.id == "" {
		return nil, errors.New("the agent is not connected")
	}
	return s.conn, nil
}

// drop forgets a connection that failed while opening.
func (s *Session) drop(c *connection) {
	s.mu.Lock()
	if s.conn == c {
		s.conn = nil
	}
	c.closing = true
	s.mu.Unlock()
	c.close()
}

func (s *Session) addNotice(severity, text string) Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tr.AddNotice(severity, text)
}

// cancelAnswersLocked declines every permission request still waiting.
func (s *Session) cancelAnswersLocked() []Item {
	var items []Item
	for id, ch := range s.answers {
		ch <- ""
		delete(s.answers, id)
		if item, ok := s.tr.ResolvePermission(id, ""); ok {
			items = append(items, item)
		}
	}
	return items
}

func (s *Session) save() {
	_ = s.store.SaveTranscript(s.rec.ID, s.Items())
}

// close ends the adapter: its stdin first, which codex-acp needs to flush its session, then a kill.
// Its session marks it closing first, under its lock.
func (c *connection) close() {
	_ = c.attach.Stdin().Close()
	done := make(chan struct{})
	go func() {
		_, _ = c.attach.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(closeGrace):
	}
	_ = c.attach.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if c.process.Refresh(ctx) != nil || c.process.Status() != sandbox.ProcessStatusExited {
		_ = c.process.Signal(ctx, sandbox.SignalKill)
	}
	cancel()
	c.cancel()
}

// onUpdate folds an agent update into the transcript and the state.
func (s *Session) onUpdate(u acp.SessionUpdate) {
	s.mu.Lock()
	items := s.tr.Apply(u)
	changed := true
	switch {
	case u.UsageUpdate != nil:
		s.st.Usage.Used, s.st.Usage.Size = u.UsageUpdate.Used, u.UsageUpdate.Size
		if u.UsageUpdate.Cost != nil {
			s.st.Usage.Cost, s.st.Usage.Currency = u.UsageUpdate.Cost.Amount, u.UsageUpdate.Cost.Currency
		}
	case u.CurrentModeUpdate != nil:
		s.st.Mode = string(u.CurrentModeUpdate.CurrentModeId)
	case u.AvailableCommandsUpdate != nil:
		s.st.Commands = s.st.Commands[:0]
		for _, c := range u.AvailableCommandsUpdate.AvailableCommands {
			cmd := SlashCommand{Name: c.Name, Description: c.Description}
			if c.Input != nil && c.Input.Unstructured != nil {
				cmd.Hint = c.Input.Unstructured.Hint
			}
			s.st.Commands = append(s.st.Commands, cmd)
		}
	case u.ConfigOptionUpdate != nil:
		s.st.Options = convertOptions(u.ConfigOptionUpdate.ConfigOptions)
	case u.SessionInfoUpdate != nil:
		if title, ok := u.SessionInfoUpdate.Title.Value(); ok && title != "" {
			s.st.Title, s.rec.Title = title, title
		}
	default:
		changed = false
	}
	st, rec := s.stateLocked(), s.rec
	s.mu.Unlock()
	s.emitItems(items...)
	if changed {
		s.obs.SessionChanged(st)
		if u.SessionInfoUpdate != nil {
			_ = s.store.PutSession(rec)
		}
	}
}

// askPermission shows the agent's question and waits for the person, or for the turn to end.
func (s *Session) askPermission(ctx context.Context, req acp.RequestPermissionRequest) acp.RequestPermissionOutcome {
	ch := make(chan string, 1)
	s.mu.Lock()
	item := s.tr.AddPermission(req)
	s.answers[item.ID] = ch
	s.mu.Unlock()
	s.emitItems(item)

	var choice string
	select {
	case choice = <-ch:
	case <-ctx.Done():
	}
	s.mu.Lock()
	delete(s.answers, item.ID)
	resolved, _ := s.tr.ResolvePermission(item.ID, choice)
	s.mu.Unlock()
	s.emitItems(resolved)
	if choice == "" {
		return acp.RequestPermissionOutcome{Cancelled: &acp.RequestPermissionOutcomeCancelled{}}
	}
	return acp.RequestPermissionOutcome{Selected: &acp.RequestPermissionOutcomeSelected{OptionId: acp.PermissionOptionId(choice)}}
}

func convertOptions(options []acp.SessionConfigOption) []ConfigOption {
	out := []ConfigOption{}
	for _, o := range options {
		switch {
		case o.Select != nil:
			c := ConfigOption{ID: string(o.Select.Id), Name: o.Select.Name, Description: deref(o.Select.Description), Type: "select", Value: string(o.Select.CurrentValue)}
			if o.Select.Category != nil {
				c.Category = string(*o.Select.Category)
			}
			if o.Select.Options.Ungrouped != nil {
				for _, v := range *o.Select.Options.Ungrouped {
					c.Choices = append(c.Choices, Choice{Value: string(v.Value), Name: v.Name, Description: deref(v.Description)})
				}
			}
			if o.Select.Options.Grouped != nil {
				for _, g := range *o.Select.Options.Grouped {
					for _, v := range g.Options {
						c.Choices = append(c.Choices, Choice{Value: string(v.Value), Name: v.Name, Description: deref(v.Description), Group: g.Name})
					}
				}
			}
			out = append(out, c)
		case o.Boolean != nil:
			c := ConfigOption{ID: string(o.Boolean.Id), Name: o.Boolean.Name, Description: deref(o.Boolean.Description), Type: "boolean", Value: fmt.Sprint(o.Boolean.CurrentValue)}
			if o.Boolean.Category != nil {
				c.Category = string(*o.Boolean.Category)
			}
			out = append(out, c)
		}
	}
	return out
}

func adapterName(info *acp.Implementation) string {
	if info == nil {
		return ""
	}
	name := info.Name
	if info.Title != nil && *info.Title != "" {
		name = *info.Title
	}
	return strings.TrimSpace(name + " " + info.Version)
}

func titleFrom(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if r := []rune(line); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return line
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// describe turns an error into one line for a person.
func describe(err error) string {
	var apiErr *sandbox.Error
	switch {
	case errors.Is(err, sandbox.ErrUnauthenticated):
		return "not signed in to Docker; check DOCKER_API_USERNAME and DOCKER_API_PAT (or DOCKER_API_TOKEN); for the local daemon, run `sbx login`"
	case errors.As(err, &apiErr) && apiErr.Message != "":
		msg := apiErr.Message
		if apiErr.Details.Field != "" {
			msg = fmt.Sprintf("%s (%s)", msg, apiErr.Details.Field)
		}
		// Keep what the call was about, without the status line and request id.
		return strings.Replace(err.Error(), apiErr.Error(), msg, 1)
	}
	return err.Error()
}
