package storage

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestMain runs the lock helper when re-executed as a second instance.
func TestMain(m *testing.M) {
	if dir := os.Getenv("MESHBRIDGE_LOCK_HELPER"); dir != "" {
		l, err := AcquireLock(dir)
		if err != nil {
			os.Stdout.WriteString("error " + err.Error() + "\n")
			os.Exit(2)
		}
		os.Stdout.WriteString("locked\n")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n') // hold until stdin closes
		_ = l.Release()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func writeLockOwner(t *testing.T, dir string, o lockOwner) {
	t.Helper()
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(o)
	if err := os.WriteFile(filepath.Join(dir, ownerFile), b, 0600); err != nil {
		t.Fatal(err)
	}
}

// deadPID returns the PID of a process that has exited.
func deadPID(t *testing.T) int {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^$")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	return c.Process.Pid
}

func TestLockExclusiveAndReleased(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "messages.json.lock")
	l, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = AcquireLock(dir); !errors.Is(err, ErrLocked) || !strings.Contains(err.Error(), "running process") {
		t.Fatal("second acquisition in a live process:", err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ownerFile))
	var o lockOwner
	if json.Unmarshal(b, &o) != nil || o.PID != os.Getpid() || o.Exe == "" {
		t.Fatalf("owner record %s", b)
	}
	if err = l.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("lock left after release")
	}
}

// A force-terminated instance leaves its lock; the owner is not running, so
// the next start takes it over.
func TestStaleLockIsRecovered(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "profiles.json.sqlite3.lock")
	writeLockOwner(t, dir, lockOwner{PID: deadPID(t), Exe: "meshbridge.exe", Created: time.Now()})
	l, err := AcquireLock(dir)
	if err != nil {
		t.Fatal("stale lock not recovered:", err)
	}
	defer l.Release()
	b, _ := os.ReadFile(filepath.Join(dir, ownerFile))
	var o lockOwner
	if json.Unmarshal(b, &o) != nil || o.PID != os.Getpid() {
		t.Fatalf("owner not replaced: %s", b)
	}
}

// A recorded start time that differs from the running process with that PID
// means the PID was reused: the lock is stale.
func TestReusedPIDIsStale(t *testing.T) {
	start, err := processStart(os.Getpid())
	if err != nil || start == "" {
		t.Skip("process start time not available on this platform")
	}
	dir := filepath.Join(t.TempDir(), "x.lock")
	writeLockOwner(t, dir, lockOwner{PID: os.Getpid(), Start: "1", Exe: "meshbridge"})
	l, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
}

// A live second instance (another process) keeps its lock until it exits.
func TestLiveSecondInstanceKeepsLock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "messages.json.lock")
	c := exec.Command(os.Args[0], "-test.run=^$")
	c.Env = append(os.Environ(), "MESHBRIDGE_LOCK_HELPER="+dir)
	stdin, _ := c.StdinPipe()
	stdout, _ := c.StdoutPipe()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "locked" {
		c.Process.Kill()
		t.Fatal(line, err)
	}
	if _, err = AcquireLock(dir); !errors.Is(err, ErrLocked) {
		c.Process.Kill()
		t.Fatal("lock of a running instance taken:", err)
	}
	// Force-terminate the instance: its lock becomes stale and is recovered.
	if err = c.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = c.Wait()
	stdin.Close()
	l, err := AcquireLock(dir)
	if err != nil {
		t.Fatal("lock of a terminated instance not recovered:", err)
	}
	l.Release()
}

// Locks without an owner record (MeshBridge 0.6.21 and earlier).
func TestOwnerlessLock(t *testing.T) {
	prev := liveMeshBridge
	t.Cleanup(func() { liveMeshBridge = prev })
	live := false
	var listErr error
	liveMeshBridge = func() (bool, error) { return live, listErr }
	dir := filepath.Join(t.TempDir(), "messages.json.lock")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireLock(dir); !errors.Is(err, ErrLocked) || !strings.Contains(err.Error(), "moments ago") {
		t.Fatal("fresh ownerless lock taken:", err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	live = true
	if _, err := AcquireLock(dir); !errors.Is(err, ErrLocked) || !strings.Contains(err.Error(), "another MeshBridge process") {
		t.Fatal("ownerless lock taken while MeshBridge runs:", err)
	}
	live, listErr = false, errors.New("no process list")
	if _, err := AcquireLock(dir); !errors.Is(err, ErrLocked) || !strings.Contains(err.Error(), "remove") {
		t.Fatal("ownerless lock taken without a process list:", err)
	}
	listErr = nil
	l, err := AcquireLock(dir)
	if err != nil {
		t.Fatal("old ownerless lock with no MeshBridge running not recovered:", err)
	}
	l.Release()
}

// Several instances recovering the same stale lock: exactly one wins.
func TestConcurrentTakeOver(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "messages.json.lock")
	writeLockOwner(t, dir, lockOwner{PID: deadPID(t), Exe: "meshbridge"})
	var wins atomic.Int32
	var wg sync.WaitGroup
	locks := make(chan *Lock, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l, err := AcquireLock(dir); err == nil {
				wins.Add(1)
				locks <- l
			}
		}()
	}
	wg.Wait()
	close(locks)
	if wins.Load() != 1 {
		t.Fatalf("%d acquisitions succeeded", wins.Load())
	}
	for l := range locks {
		l.Release()
	}
}

func TestIsMeshBridge(t *testing.T) {
	for name, want := range map[string]bool{"MeshBridge.exe": true, "meshbridge": true, filepath.Join("x", "meshbridge-desktop.exe"): true, "storage.test.exe": false, "bash": false} {
		if isMeshBridge(name) != want {
			t.Error(name)
		}
	}
	if _, err := liveMeshBridge(); err != nil {
		t.Log("process listing unavailable here:", err)
	}
}
