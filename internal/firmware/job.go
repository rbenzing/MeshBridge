package firmware

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	errCancelled = errors.New("cancelled by the operator")
	errNoSync    = errors.New("the ROM loader did not answer SYNC")
)

// portError wraps a failure to control the serial port itself.
type portError struct{ err error }

func (e *portError) Error() string { return "serial port control failed: " + e.err.Error() }
func (e *portError) Unwrap() error { return e.err }

// volumeError wraps a failure to create or write the file on a UF2 volume.
type volumeError struct{ err error }

func (e *volumeError) Error() string { return e.err.Error() }
func (e *volumeError) Unwrap() error { return e.err }

type verifyError struct {
	name, got, want string
}

func (e *verifyError) Error() string {
	return fmt.Sprintf("%s: flash MD5 %s does not match the artifact's %s", e.name, e.got, e.want)
}

type region struct {
	w        Write
	begun    bool
	acked    int64
	written  bool
	verified bool
}

type job struct {
	m    *Manager
	id   string
	plan Plan
	art  *Artifacts
	ep   Endpoint
	key  string
	done chan struct{}

	mu     sync.Mutex
	st     Status
	cancel bool

	// Owned by the job goroutine.
	regions      []*region
	linesTouched bool // a reset sequence was driven on DTR/RTS
}

type result struct {
	state    State
	code     Code
	detail   string
	device   string
	recovery []string
	verified []string
}

func (j *job) doneCh() <-chan struct{} { return j.done }

func (j *job) snapshot() Status {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := j.st
	s.Recovery = append([]string(nil), s.Recovery...)
	s.Verified = append([]string(nil), s.Verified...)
	s.NotVerified = append([]string(nil), s.NotVerified...)
	if s.Bootloader != nil {
		b := *s.Bootloader
		s.Bootloader = &b
	}
	if s.FinishedAt != nil {
		t := *s.FinishedAt
		s.FinishedAt = &t
	}
	return s
}

func (j *job) update(f func(*Status)) {
	j.mu.Lock()
	f(&j.st)
	j.st.UpdatedAt = j.m.opts.Now()
	j.mu.Unlock()
}

func (j *job) phase(p Phase, msg string) {
	j.update(func(s *Status) { s.Phase, s.Message = p, msg })
}

func (j *job) requestCancel() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.st.State.Terminal() {
		return
	}
	j.cancel = true
	j.st.CancelRequested = true
	if j.st.Phase == PhaseWriting {
		j.st.Message = "cancel requested: the region being written will be completed first, because stopping inside it would leave it half-erased"
	}
}

func (j *job) cancelled() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.cancel
}

func (j *job) run() {
	defer j.m.wg.Done()
	var res result
	if j.plan.Method == MethodESPSerial {
		res = j.runESP()
	} else {
		res = j.runUF2()
	}
	j.finish(res)
}

func (j *job) finish(res result) {
	if j.ep.Port != nil {
		_ = j.ep.Port.Close()
	}
	now := j.m.opts.Now()
	j.mu.Lock()
	j.st.State, j.st.Code, j.st.Detail = res.state, res.code, res.detail
	j.st.DeviceState, j.st.Recovery, j.st.Verified = res.device, res.recovery, res.verified
	j.st.UpdatedAt = now
	j.st.FinishedAt = &now
	switch res.state {
	case StateSucceeded, StateCopied:
		j.st.Message = "finished"
	default:
		j.st.Message = string(res.state) + ": " + res.detail
	}
	out := Outcome{
		JobID: j.id, PlanDigest: j.st.PlanDigest, Kind: j.plan.Kind, Method: j.plan.Method,
		Project: j.plan.Project, Version: j.plan.Version, Board: j.plan.Board,
		Port: j.plan.Port.Address, Authentication: j.plan.Authentication.Status,
		State: res.state, Phase: j.st.Phase, Code: res.code, Detail: res.detail, DeviceState: res.device,
		Verified: append([]string(nil), res.verified...), BytesWritten: j.st.BytesWritten,
		TotalBytes: j.st.TotalBytes, StartedAt: j.st.StartedAt, FinishedAt: now,
	}
	if j.plan.Method == MethodUF2 {
		out.Port = "uf2-volume"
	}
	j.mu.Unlock()
	var recErr error
	if j.m.opts.Recorder != nil {
		recErr = j.m.opts.Recorder.RecordFirmwareJob(out)
	}
	if recErr != nil {
		j.update(func(s *Status) { s.RecordError = recErr.Error() })
	}
	j.m.finished(j) // before done: whoever waited may start the next job on this port at once
	close(j.done)
}

// classify maps an error to a terminal state and code.
func classify(err error) (State, Code, string) {
	var r *Refusal
	var re *romError
	var pe *portError
	var ve *verifyError
	var vol *volumeError
	switch {
	case errors.As(err, &r):
		return StateRefused, r.Code, r.Detail
	case errors.Is(err, errCancelled):
		return StateCancelled, CodeCancelled, err.Error()
	case errors.Is(err, errNoSync):
		return StateFailed, CodeNoSync, err.Error()
	case errors.Is(err, errLinkLost):
		return StateFailed, CodeLinkLost, err.Error()
	case errors.Is(err, errTimeout):
		return StateFailed, CodeDeviceTimeout, err.Error()
	case errors.As(err, &re):
		return StateFailed, CodeROMError, err.Error()
	case errors.As(err, &pe):
		return StateFailed, CodePortControl, err.Error()
	case errors.As(err, &ve):
		return StateFailed, CodeVerifyMismatch, err.Error()
	case errors.As(err, &vol):
		return StateFailed, CodeVolumeWrite, err.Error()
	}
	return StateFailed, CodeProtocol, err.Error()
}

func joinOr(items []string, none string) string {
	if len(items) == 0 {
		return none
	}
	return strings.Join(items, "; ")
}

func describeWrite(w Write) string {
	return fmt.Sprintf("%s (%s at %#x, %s)", w.Name, w.Region, w.Offset, fmtBytes(w.Size))
}

func sleepFor(d time.Duration) { time.Sleep(d) }
