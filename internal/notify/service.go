// Package notify implements opt-in, content-free desktop notifications.
package notify

import (
	"errors"
	"runtime"
	"sync"
	"time"
)

type Sink interface {
	Show(uint64) error
	Pump()
	Close()
}
type Status struct {
	Enabled   bool   `json:"enabled"`
	Submitted uint64 `json:"submitted"`
	LastError string `json:"lastError,omitempty"`
}
type command struct {
	enable bool
	done   chan error
}
type Service struct {
	mu         sync.RWMutex
	status     Status
	cmd        chan command
	stop, done chan struct{}
	once       sync.Once
}

// The sink is opened, used and closed on one OS thread (required by Win32).
// Count reads the durable incoming-arrival counter, not message text or sender IDs.
func New(count func() uint64, open func() (Sink, error), interval time.Duration) *Service {
	s := &Service{cmd: make(chan command), stop: make(chan struct{}), done: make(chan struct{})}
	go s.run(count, open, interval)
	return s
}
func (s *Service) Status() Status { s.mu.RLock(); defer s.mu.RUnlock(); return s.status }
func (s *Service) Enable(v bool) error {
	c := command{v, make(chan error, 1)}
	select {
	case s.cmd <- c:
	case <-s.done:
		return errors.New("notification service closed")
	}
	select {
	case e := <-c.done:
		return e
	case <-s.done:
		return errors.New("notification service closed")
	}
}
func (s *Service) Close()       { s.once.Do(func() { close(s.stop) }); <-s.done }
func (s *Service) set(v Status) { s.mu.Lock(); s.status = v; s.mu.Unlock() }
func (s *Service) run(count func() uint64, open func() (Sink, error), interval time.Duration) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var sink Sink
	var baseline uint64
	var st Status
	defer func() {
		if sink != nil {
			sink.Close()
		}
		st.Enabled = false
		s.set(st)
	}()
	for {
		select {
		case <-s.stop:
			return
		case c := <-s.cmd:
			if !c.enable {
				if sink != nil {
					sink.Close()
					sink = nil
				}
				st.Enabled = false
				st.LastError = ""
				s.set(st)
				c.done <- nil
				continue
			}
			if sink != nil {
				c.done <- nil
				continue
			}
			var err error
			sink, err = open()
			if err != nil {
				st.LastError = err.Error()
				st.Enabled = false
				s.set(st)
				c.done <- err
				continue
			}
			baseline = count()
			st.Enabled = true
			st.LastError = ""
			s.set(st)
			c.done <- nil
		case <-ticker.C:
			if sink == nil {
				continue
			}
			sink.Pump()
			now := count()
			if now <= baseline {
				baseline = now
				continue
			}
			delta := now - baseline
			baseline = now
			if err := sink.Show(delta); err != nil {
				st.LastError = err.Error()
				sink.Close()
				sink = nil
				st.Enabled = false
			} else {
				st.Submitted += delta
				st.LastError = ""
			}
			s.set(st)
		}
	}
}
