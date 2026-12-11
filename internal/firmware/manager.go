package firmware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"runtime"
	"strings"
	"sync"
	"time"
)

// State is a job's lifecycle state.
type State string

const (
	StateRunning State = "running"
	// StateSucceeded: ESP regions written, verified by ROM MD5 read-back and
	// a reset was issued (or requested from the operator in manual mode).
	StateSucceeded State = "succeeded"
	// StateCopied: the UF2 file was copied and flushed. The bootloader's
	// acceptance is not observable from the host.
	StateCopied    State = "copied-unverified"
	StateFailed    State = "failed"
	StateCancelled State = "cancelled"
	StateRefused   State = "refused"
)

// Terminal reports whether s is final.
func (s State) Terminal() bool { return s != StateRunning && s != "" }

// Phase is the step a job is in.
type Phase string

const (
	PhaseStarting       Phase = "starting"
	PhaseEnterBootload  Phase = "entering-bootloader"
	PhaseSyncing        Phase = "syncing"
	PhaseDetecting      Phase = "detecting-chip"
	PhaseAttaching      Phase = "attaching-flash"
	PhaseValidating     Phase = "validating-device"
	PhaseWriting        Phase = "writing"
	PhaseVerifying      Phase = "verifying"
	PhaseResetting      Phase = "resetting"
	PhaseCheckingVolume Phase = "checking-volume"
	PhaseCopying        Phase = "copying"
	PhaseObserving      Phase = "observing-volume"
	PhaseDone           Phase = "done"
)

// Failure codes (in addition to the refusal codes).
const (
	CodeLinkLost       Code = "link-lost"
	CodeDeviceTimeout  Code = "device-timeout"
	CodeROMError       Code = "rom-error"
	CodeVerifyMismatch Code = "verify-mismatch"
	CodeCancelled      Code = "cancelled"
	CodeVolumeWrite    Code = "volume-write-failed"
	CodePortControl    Code = "port-control-failed"
	CodeProtocol       Code = "protocol-error" // the ROM loader answered, but not as documented
)

// ErrUnknownJob reports a job ID the manager does not hold (never started or
// already dropped from the retained history).
var ErrUnknownJob = errors.New("firmware: unknown job")

// Status is a point-in-time snapshot of a job, safe to serialise for polling.
type Status struct {
	JobID           string            `json:"jobId"`
	PlanDigest      string            `json:"planDigest"`
	Kind            Kind              `json:"kind"`
	Method          string            `json:"method"`
	Project         string            `json:"project"`
	Version         string            `json:"version"`
	Board           string            `json:"board"`
	State           State             `json:"state"`
	Phase           Phase             `json:"phase"`
	CurrentFile     string            `json:"currentFile,omitempty"`
	BytesWritten    int64             `json:"bytesWritten"`
	TotalBytes      int64             `json:"totalBytes"`
	CancelRequested bool              `json:"cancelRequested"`
	Message         string            `json:"message"`
	Code            Code              `json:"code,omitempty"`
	Detail          string            `json:"detail,omitempty"`
	DeviceState     string            `json:"deviceState,omitempty"`
	Recovery        []string          `json:"recovery,omitempty"`
	Verified        []string          `json:"verified,omitempty"`
	NotVerified     []string          `json:"notVerified,omitempty"`
	Bootloader      *BootloaderReport `json:"bootloader,omitempty"`
	RecordError     string            `json:"recordError,omitempty"`
	StartedAt       time.Time         `json:"startedAt"`
	UpdatedAt       time.Time         `json:"updatedAt"`
	FinishedAt      *time.Time        `json:"finishedAt,omitempty"`
}

// Outcome is handed to the Recorder once per job, at its terminal state.
type Outcome struct {
	JobID          string    `json:"jobId"`
	PlanDigest     string    `json:"planDigest"`
	Kind           Kind      `json:"kind"`
	Method         string    `json:"method"`
	Project        string    `json:"project"`
	Version        string    `json:"version"`
	Board          string    `json:"board"`
	Port           string    `json:"port"`
	Authentication string    `json:"authentication"`
	State          State     `json:"state"`
	Phase          Phase     `json:"phase"`
	Code           Code      `json:"code,omitempty"`
	Detail         string    `json:"detail,omitempty"`
	DeviceState    string    `json:"deviceState"`
	Verified       []string  `json:"verified,omitempty"`
	BytesWritten   int64     `json:"bytesWritten"`
	TotalBytes     int64     `json:"totalBytes"`
	StartedAt      time.Time `json:"startedAt"`
	FinishedAt     time.Time `json:"finishedAt"`
}

// Recorder receives job outcomes, typically for the audit store. It is
// called from the job's goroutine; an error is reported in Status.RecordError.
type Recorder interface {
	RecordFirmwareJob(Outcome) error
}

// Endpoint is the exclusively owned device connection for a job: Port for
// ESP plans, Volume for UF2 plans. Manager.Start takes ownership and closes
// Port when the job ends; on a Start error the caller keeps ownership.
type Endpoint struct {
	Port   Port
	Volume Volume
}

// Timeouts bound every device interaction. Zero fields take the defaults.
type Timeouts struct {
	Command         time.Duration // default 3 s (esptool DEFAULT_TIMEOUT)
	Sync            time.Duration // default 100 ms per SYNC (esptool SYNC_TIMEOUT)
	ConnectAttempts int           // default 7 reset+sync attempts (esptool)
	ManualSync      time.Duration // default 10 s of SYNC attempts in manual mode
	ErasePerMB      time.Duration // default 40 s/MB for FLASH_BEGIN (esptool)
	MD5PerMB        time.Duration // default 8 s/MB for SPI_FLASH_MD5 (esptool)
	VolumeObserve   time.Duration // default 15 s waiting for a UF2 volume to detach
}

func (t Timeouts) withDefaults() Timeouts {
	if t.Command <= 0 {
		t.Command = 3 * time.Second
	}
	if t.Sync <= 0 {
		t.Sync = 100 * time.Millisecond
	}
	if t.ConnectAttempts <= 0 {
		t.ConnectAttempts = 7
	}
	if t.ManualSync <= 0 {
		t.ManualSync = 10 * time.Second
	}
	if t.ErasePerMB <= 0 {
		t.ErasePerMB = 40 * time.Second
	}
	if t.MD5PerMB <= 0 {
		t.MD5PerMB = 8 * time.Second
	}
	if t.VolumeObserve <= 0 {
		t.VolumeObserve = 15 * time.Second
	}
	return t
}

// Options configure a Manager.
type Options struct {
	Recorder       Recorder
	Timeouts       Timeouts
	MaxIdentityAge time.Duration    // default DefaultMaxIdentityAge
	KeepFinished   int              // finished jobs kept for Status; default 32
	Now            func() time.Time // default time.Now
}

// Manager runs firmware jobs, one per port or volume at a time.
type Manager struct {
	opts   Options
	mu     sync.Mutex
	jobs   map[string]*job
	order  []string
	busy   map[string]string // endpoint key -> running job ID
	closed bool
	wg     sync.WaitGroup
}

// NewManager returns a Manager.
func NewManager(opts Options) *Manager {
	opts.Timeouts = opts.Timeouts.withDefaults()
	if opts.MaxIdentityAge <= 0 {
		opts.MaxIdentityAge = DefaultMaxIdentityAge
	}
	if opts.KeepFinished <= 0 {
		opts.KeepFinished = 32
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Manager{opts: opts, jobs: map[string]*job{}, busy: map[string]string{}}
}

func endpointKey(p Plan) string {
	if p.Method == MethodUF2 {
		v := strings.TrimRight(p.Port.Volume, `\/`)
		if runtime.GOOS == "windows" {
			v = strings.ToUpper(v)
		}
		return "uf2:" + v
	}
	a := strings.TrimSpace(p.Port.Address)
	if runtime.GOOS == "windows" {
		a = strings.ToUpper(a)
	}
	return "serial:" + a
}

// Start validates that plan is the approved one (approvedDigest must equal
// plan.Digest()), that the artifacts still match it, that the identity is
// still fresh and that no other job uses the same port, then starts the job
// and returns its ID. Nothing is sent to the device before Start returns.
func (m *Manager) Start(plan Plan, approvedDigest string, art *Artifacts, ep Endpoint) (string, error) {
	if plan.Format != PlanFormat {
		return "", refuse(CodePlanDigest, "not a plan produced by NewPlan")
	}
	if d := plan.Digest(); approvedDigest == "" || d != approvedDigest {
		return "", refuse(CodePlanDigest, "the plan does not match the approved digest")
	}
	if err := art.verify(plan.Writes); err != nil {
		return "", err
	}
	now := m.opts.Now()
	if age := now.Sub(plan.Identity.CapturedAt); age > m.opts.MaxIdentityAge || age < -time.Minute {
		return "", refuse(CodeIdentityStale, "the identity in the plan was captured %s ago; capture it again and re-plan", age.Round(time.Second))
	}
	switch plan.Method {
	case MethodESPSerial:
		if ep.Port == nil || ep.Volume != nil {
			return "", refuse(CodeUnsupportedTransport, "an ESP plan needs an exclusively owned serial port")
		}
	case MethodUF2:
		if ep.Volume == nil || ep.Port != nil {
			return "", refuse(CodeUnsupportedTransport, "a UF2 plan needs the bootloader volume")
		}
	default:
		return "", refuse(CodeTargetMethodMismatch, "unknown method %q", plan.Method)
	}
	key := endpointKey(plan)
	id, err := newJobID()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", refuse(CodeManagerClosed, "the firmware manager is shut down")
	}
	if other := m.busy[key]; other != "" {
		m.mu.Unlock()
		return "", refuse(CodePortBusy, "another firmware job (%s) is running on this port", other)
	}
	j := &job{
		m: m, id: id, plan: plan, art: art, ep: ep, key: key, done: make(chan struct{}),
		st: Status{
			JobID: id, PlanDigest: approvedDigest, Kind: plan.Kind, Method: plan.Method,
			Project: plan.Project, Version: plan.Version, Board: plan.Board,
			State: StateRunning, Phase: PhaseStarting, TotalBytes: plan.TotalBytes,
			Message: "starting", NotVerified: append([]string(nil), plan.NotVerified...),
			StartedAt: now, UpdatedAt: now,
		},
	}
	m.busy[key] = id
	m.jobs[id] = j
	m.order = append(m.order, id)
	m.wg.Add(1)
	m.mu.Unlock()
	go j.run()
	return id, nil
}

func newJobID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// Status returns a snapshot of a job.
func (m *Manager) Status(id string) (Status, bool) {
	m.mu.Lock()
	j := m.jobs[id]
	m.mu.Unlock()
	if j == nil {
		return Status{}, false
	}
	return j.snapshot(), true
}

// Jobs returns snapshots of all retained jobs, oldest first.
func (m *Manager) Jobs() []Status {
	m.mu.Lock()
	js := make([]*job, 0, len(m.order))
	for _, id := range m.order {
		js = append(js, m.jobs[id])
	}
	m.mu.Unlock()
	out := make([]Status, 0, len(js))
	for _, j := range js {
		out = append(out, j.snapshot())
	}
	return out
}

// Cancel asks a job to stop at its next safe point. Before any flash erase
// the job stops at once and nothing has been written. Once a region's erase
// has begun the job finishes that region (interrupting it would leave it
// half-erased), verifies what it wrote and then stops; a UF2 copy stops
// between 32 KiB chunks. Cancel returns ErrUnknownJob for an unknown ID.
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	j := m.jobs[id]
	m.mu.Unlock()
	if j == nil {
		return ErrUnknownJob
	}
	j.requestCancel()
	return nil
}

// Wait blocks until the job is terminal or ctx ends.
func (m *Manager) Wait(ctx context.Context, id string) (Status, error) {
	m.mu.Lock()
	j := m.jobs[id]
	m.mu.Unlock()
	if j == nil {
		return Status{}, ErrUnknownJob
	}
	select {
	case <-j.doneCh():
		return j.snapshot(), nil
	case <-ctx.Done():
		return j.snapshot(), ctx.Err()
	}
}

// Close refuses new jobs, asks running jobs to cancel at their next safe
// point and waits for them to finish.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	js := make([]*job, 0, len(m.jobs))
	for _, j := range m.jobs {
		js = append(js, j)
	}
	m.mu.Unlock()
	for _, j := range js {
		j.requestCancel()
	}
	m.wg.Wait()
}

func (m *Manager) finished(j *job) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy[j.key] == j.id {
		delete(m.busy, j.key)
	}
	var done []string
	for _, id := range m.order {
		if m.jobs[id].snapshot().State.Terminal() {
			done = append(done, id)
		}
	}
	for len(done) > m.opts.KeepFinished {
		id := done[0]
		done = done[1:]
		delete(m.jobs, id)
		for i, o := range m.order {
			if o == id {
				m.order = append(m.order[:i], m.order[i+1:]...)
				break
			}
		}
	}
}
