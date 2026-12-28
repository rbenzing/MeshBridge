package session

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// simRadio connects m to a persistent simulated radio and, like the radio
// hub's automatic reconnect, reconnects it whenever the link drops until the
// test ends or reconnect is switched off.
type simRadio struct {
	t         *testing.T
	m         *Manager
	dev       *mt.SimDevice
	reconnect atomic.Bool
	dial      func(context.Context, transport.Spec) (transport.Link, error) // nil: the plain simulated link
}

func newSimRadio(t *testing.T) *simRadio {
	return newSimRadioWith(t, mt.SimOptions{})
}

// newSimRadioWith is newSimRadio for a radio with options.
func newSimRadioWith(t *testing.T, o mt.SimOptions) *simRadio {
	r := &simRadio{t: t, m: new(Manager), dev: mt.NewSimDevice(o)}
	t.Cleanup(r.start())
	return r
}

// start connects and keeps reconnecting until the returned function is called. That function waits for the reconnect
// loop to end before it disconnects, so that the loop cannot open one more session afterwards.
func (r *simRadio) start() (end func()) {
	r.t.Helper()
	r.reconnect.Store(true)
	r.connect()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		r.loop(stop)
	}()
	return func() {
		close(stop)
		<-done
		r.m.Disconnect()
	}
}

func (r *simRadio) open(ctx context.Context, s transport.Spec) (transport.Link, error) {
	if r.dial != nil {
		return r.dial(ctx, s)
	}
	l, e := r.dev.Open()
	if e != nil {
		return nil, e
	}
	return l.(net.Conn), nil
}

func (r *simRadio) connect() {
	r.t.Helper()
	if e := r.m.ConnectUsing(context.Background(), transport.Spec{Kind: "serial", Address: "SIM", Protocol: "meshtastic"}, r.open); e != nil {
		r.t.Fatal(e)
	}
	r.waitReady()
}

func (r *simRadio) waitReady() {
	r.t.Helper()
	until := time.Now().Add(2 * time.Second)
	for !r.m.Snapshot(0).Ready {
		if time.Now().After(until) {
			r.t.Fatal("not ready")
		}
		time.Sleep(time.Millisecond)
	}
}

func (r *simRadio) loop(stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case <-time.After(20 * time.Millisecond):
		}
		if r.reconnect.Load() && !r.m.Snapshot(0).Connected {
			_ = r.m.ConnectUsing(context.Background(), transport.Spec{Kind: "serial", Address: "SIM", Protocol: "meshtastic"}, r.open)
		}
	}
}

func TestLocalDisplayAdmin(t *testing.T) {
	r := newSimRadio(t)
	m := r.m
	before, e := m.DisplaySettings(nil)
	if e != nil || before.Revision == "" || before.Display.ScreenOnSeconds != 60 {
		t.Fatalf("%+v %v", before, e)
	}
	seconds := uint32(120)
	flip := true
	carousel := uint32(90)
	edit := mt.DisplayEdit{Local: before.Local, Revision: before.Revision, Confirm: true, ConfirmReboot: true, ScreenOnSeconds: &seconds, Flip: &flip, CarouselSeconds: &carousel, Bold: &flip, WakeOnMotion: &flip}
	wrong := edit
	wrong.Local++
	if _, e = m.DisplaySettings(&wrong); e == nil {
		t.Fatal("wrong radio accepted")
	}
	unconfirmed := edit
	unconfirmed.Confirm = false
	if _, e = m.DisplaySettings(&unconfirmed); e == nil {
		t.Fatal("unconfirmed write")
	}
	noReboot := edit
	noReboot.ConfirmReboot = false
	if _, e = m.DisplaySettings(&noReboot); e == nil || !strings.Contains(e.Error(), "confirmReboot") {
		t.Fatalf("write without reboot confirmation: %v", e)
	}
	after, e := m.DisplaySettings(&edit)
	if e != nil || after.Display.ScreenOnSeconds != 120 || !after.Display.Flip || after.Display.OLED != 1 || after.Display.CarouselSeconds != carousel || !after.Display.Bold || !after.Display.WakeOnMotion {
		t.Fatalf("%+v %v", after, e)
	}
	if reboots, commits := r.dev.Stats(); reboots != 1 || commits != 1 {
		t.Fatalf("reboots %d commits %d", reboots, commits)
	}
	if _, e = m.DisplaySettings(&edit); e == nil {
		t.Fatal("revision from before the reboot accepted")
	}
}

// Without a reconnect the write is reported as written but unverified, never
// as successful, and it is not retried.
func TestDisplayWriteUnverifiedWhenRadioStaysDown(t *testing.T) {
	r := newSimRadio(t)
	r.m.SetMeshtasticRebootWait(500 * time.Millisecond)
	before, e := r.m.DisplaySettings(nil)
	if e != nil {
		t.Fatal(e)
	}
	r.dev.SetDown(true)
	n := uint32(300)
	_, e = r.m.DisplaySettings(&mt.DisplayEdit{Local: before.Local, Revision: before.Revision, Confirm: true, ConfirmReboot: true, ScreenOnSeconds: &n})
	if !errors.Is(e, ErrUnverified) || !strings.Contains(e.Error(), "rebooting/unreachable") {
		t.Fatalf("unexpected result %v", e)
	}
	if _, commits := r.dev.Stats(); commits != 1 {
		t.Fatalf("write retried or missing: %d commits", commits)
	}
	r.dev.SetDown(false)
	r.waitReady()
	d, e := r.m.DisplaySettings(nil)
	if e != nil || d.Display.ScreenOnSeconds != 300 {
		t.Fatalf("committed setting not present after the radio returned: %+v %v", d, e)
	}
}

func TestDisplayCorrelation(t *testing.T) {
	m := &Manager{local: 1, generation: 2}
	p := &displayPending{id: 3, local: 1, generation: 2, section: "config.display", result: make(chan displayResult, 1)}
	m.displayPending = p
	for _, a := range []mt.AdminDisplayReply{
		{RequestID: 4, From: 1, To: 1, Section: "config.display"},
		{RequestID: 3, From: 9, To: 1, Section: "config.display"},
		{RequestID: 3, From: 1, To: 9, Section: "config.display"},
		{RequestID: 3, From: 1, To: 1, Section: "config.device"}, // another section
		{RequestID: 3, From: 1, To: 1, Section: "channel.0"},
		{RequestID: 3, From: 1, To: 1},
	} {
		m.receiveDisplayLocked(mt.Update{AdminDisplay: &a})
		if len(p.result) != 0 {
			t.Fatalf("unrelated response matched: %+v", a)
		}
	}
	m.receiveDisplayLocked(mt.Update{AdminDisplay: &mt.AdminDisplayReply{RequestID: 3, From: 1, To: 1, Section: "config.display"}})
	if len(p.result) != 1 {
		t.Fatal("matching response lost")
	}
}

func TestDisplayAdminTimeout(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	m := &Manager{link: a, ready: true, local: 1, generation: 1, spec: transport.Spec{Protocol: "meshtastic"}}
	go io.Copy(io.Discard, b)
	start := time.Now()
	_, e := m.adminExchange(1, 1, "config.display", func(id uint32) ([]byte, error) { return mt.ReadSectionRequest(1, id, "config.display") })
	if e == nil || !strings.Contains(e.Error(), "timed out") || time.Since(start) < 4*time.Second {
		t.Fatalf("unexpected timeout result %v", e)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.displayPending != nil {
		t.Fatal("pending exchange leaked")
	}
}
