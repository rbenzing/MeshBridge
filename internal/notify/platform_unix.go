//go:build !windows

package notify

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"time"
)

type commandSink struct {
	path string
	mac  bool
}

func OpenPlatform() (Sink, error) {
	switch runtime.GOOS {
	case "linux":
		p, e := exec.LookPath("notify-send")
		if e != nil {
			return nil, errors.New("desktop notification helper notify-send is unavailable")
		}
		return &commandSink{path: p}, nil
	case "darwin":
		return &commandSink{path: "/usr/bin/osascript", mac: true}, nil
	default:
		return nil, errors.New("native notifications unsupported on this OS")
	}
}
func (s *commandSink) Show(n uint64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body := fmt.Sprintf("%d new mesh message(s). Open MeshBridge to view.", n)
	args := []string{"--app-name=MeshBridge", "MeshBridge", body}
	if s.mac {
		args = []string{"-e", `display notification "` + body + `" with title "MeshBridge"`}
	}
	if e := exec.CommandContext(ctx, s.path, args...).Run(); e != nil {
		return fmt.Errorf("desktop notification submission: %w", e)
	}
	return nil
}
func (s *commandSink) Pump()  {}
func (s *commandSink) Close() {}
