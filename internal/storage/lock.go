package storage

// Single-instance lock directories (history `messages.json.lock`, profiles
// `profiles.json.sqlite3.lock`) with stale-lock recovery (docs/STORAGE.md).
//
// A lock is a directory created with os.Mkdir (atomic on every supported
// OS) holding owner.json: the owner's process ID, the process start time
// where the OS reports it, and the executable name. When the directory
// already exists:
//   - an owner that is still running (same PID and, where available, the same
//     start time, so a reused PID is not mistaken for the owner) keeps the
//     lock and the open is refused;
//   - an owner that is not running left a stale lock (a force-terminated
//     instance), which is taken over;
//   - a lock without an owner record (written by MeshBridge 0.6.21 or
//     earlier, or by an instance killed between creating the directory and
//     writing the record) is stale only if it is older than OwnerlessGrace and
//     no other MeshBridge process is running; if running processes cannot be
//     listed, it is kept (fail closed) and the error says how to remove it.
// Take-over is serialised by a second, short-lived directory (dir +
// ".takeover") so two instances starting together cannot both take a lock.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// OwnerlessGrace is how old a lock without an owner record must be before it
// may be treated as stale.
const OwnerlessGrace = 30 * time.Second

const (
	ownerFile     = "owner.json"
	takeoverGrace = 10 * time.Second
	maxOwnerBytes = 4096
)

// ErrLocked reports a lock held by a running process.
var ErrLocked = errors.New("locked by another running MeshBridge instance")

// Lock is a held lock directory.
type Lock struct{ dir string }

type lockOwner struct {
	PID     int       `json:"pid"`
	Start   string    `json:"start,omitempty"`
	Exe     string    `json:"exe"`
	Created time.Time `json:"created"`
}

// Process inspection, replaced in tests.
var (
	processAlive   = osProcessAlive   // (pid, recorded start) -> running
	processStart   = osProcessStart   // own process start token, "" if unknown
	liveMeshBridge = osLiveMeshBridge // another MeshBridge process is running
)

// isMeshBridge reports whether an executable name is a MeshBridge binary.
func isMeshBridge(name string) bool {
	n := strings.ToLower(filepath.Base(name))
	return strings.HasPrefix(strings.TrimSuffix(n, ".exe"), "meshbridge")
}

func writeOwner(dir string) error {
	exe, _ := os.Executable()
	start, _ := processStart(os.Getpid())
	b, _ := json.Marshal(lockOwner{PID: os.Getpid(), Start: start, Exe: filepath.Base(exe), Created: time.Now().UTC()})
	f, err := os.OpenFile(filepath.Join(dir, ownerFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// staleness decides whether an existing lock may be taken over; why explains
// a refusal.
func staleness(dir string) (stale bool, why string, err error) {
	b, err := os.ReadFile(filepath.Join(dir, ownerFile))
	if err == nil && len(b) <= maxOwnerBytes {
		var o lockOwner
		if json.Unmarshal(b, &o) == nil && o.PID > 0 {
			alive, err := processAlive(o.PID, o.Start)
			if err != nil {
				return false, "", fmt.Errorf("lock %s: cannot check its owner (process %d): %w", dir, o.PID, err)
			}
			if alive {
				return false, fmt.Sprintf("held by running process %d (%s)", o.PID, o.Exe), nil
			}
			return true, "", nil
		}
	} else if err != nil && !os.IsNotExist(err) {
		return false, "", err
	}
	// No (readable) owner record: an older version's lock, or one being created.
	info, err := os.Stat(dir)
	if err != nil {
		return false, "", err
	}
	if time.Since(info.ModTime()) < OwnerlessGrace {
		return false, "without an owner record and created moments ago (another instance may be starting)", nil
	}
	live, err := liveMeshBridge()
	if err != nil {
		return false, fmt.Sprintf("without an owner record, and running processes cannot be listed (%v); if no MeshBridge is running, remove %s", err, dir), nil
	}
	if live {
		return false, "without an owner record while another MeshBridge process is running", nil
	}
	return true, "", nil
}

// AcquireLock takes the lock directory dir, recovering a stale lock (see the
// file comment). It refuses with ErrLocked when a running process holds it.
func AcquireLock(dir string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 50; attempt++ {
		err := os.Mkdir(dir, 0700)
		if err == nil {
			if err = writeOwner(dir); err != nil {
				_ = os.Remove(filepath.Join(dir, ownerFile))
				_ = os.Remove(dir)
				return nil, fmt.Errorf("lock %s: %w", dir, err)
			}
			return &Lock{dir: dir}, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		stale, why, err := staleness(dir)
		if err != nil {
			return nil, err
		}
		if !stale {
			return nil, fmt.Errorf("%w: lock %s %s", ErrLocked, dir, why)
		}
		taken, err := takeOver(dir)
		if err != nil {
			return nil, err
		}
		if taken {
			return &Lock{dir: dir}, nil
		}
		time.Sleep(20 * time.Millisecond) // another instance is taking over
	}
	return nil, fmt.Errorf("lock %s: contention while recovering a stale lock; try again", dir)
}

// takeOver replaces a stale lock with one owned by this process, under the
// take-over directory. It returns false when another instance holds the
// take-over directory or the lock changed meanwhile.
func takeOver(dir string) (bool, error) {
	guard := dir + ".takeover"
	if err := os.Mkdir(guard, 0700); err != nil {
		if !os.IsExist(err) {
			return false, err
		}
		// A take-over takes milliseconds; an old guard was left by a crash.
		if info, e := os.Stat(guard); e == nil && time.Since(info.ModTime()) > takeoverGrace {
			_ = os.Remove(guard)
		}
		return false, nil
	}
	defer os.Remove(guard)
	stale, _, err := staleness(dir) // re-check under the guard
	if err != nil || !stale {
		return false, err
	}
	if err = os.Remove(filepath.Join(dir, ownerFile)); err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("stale lock %s: %w", dir, err)
	}
	if err = os.Remove(dir); err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("stale lock %s (remove unexpected files by hand): %w", dir, err)
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		if os.IsExist(err) {
			return false, nil
		}
		return false, err
	}
	if err = writeOwner(dir); err != nil {
		_ = os.Remove(filepath.Join(dir, ownerFile))
		_ = os.Remove(dir)
		return false, fmt.Errorf("lock %s: %w", dir, err)
	}
	return true, nil
}

// Release removes the lock.
func (l *Lock) Release() error {
	if l == nil {
		return nil
	}
	err := os.Remove(filepath.Join(l.dir, ownerFile))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Remove(l.dir)
}
