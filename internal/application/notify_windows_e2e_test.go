//go:build windows

package application

// Native Windows notification verification through the production path:
// application.Open -> Bridge "notifications/set" -> notify.Service ->
// notify.OpenPlatform (Shell_NotifyIconW). The OS side is observed
// independently of MeshBridge code:
//   - the Windows notification platform (UserNotificationListener, queried by
//     PowerShell) for the notifications it holds for this executable, and
//   - the shell (EnumWindows + Shell_NotifyIconGetRect) for the
//     notification-area icon.
// It shows real notifications, so it only runs when
// MESHBRIDGE_WINDOWS_NOTIFY_E2E=1. Only notifications attributed to this test
// executable are read or printed; other applications' notifications are
// never output.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const (
	notifyE2EEnv        = "MESHBRIDGE_WINDOWS_NOTIFY_E2E"
	notifyHelperEnv     = "MESHBRIDGE_WINDOWS_NOTIFY_HELPER_DIR"
	notifyHelperModeEnv = "MESHBRIDGE_WINDOWS_NOTIFY_HELPER_MODE"
	// Synthetic content that must never reach the OS notification.
	canaryText    = "CANARY-TEXT-5c1e9b"
	canaryAddress = "canary-radio-a41f"
	canaryRadio   = "canaryradio7d2"
)

// Strings that identify message content, sender, radio or channel.
var forbidden = []string{canaryText, "Echo", canaryAddress, canaryRadio, "default", "87654321", "12345678",
	"Demo", "Simulated Heltec", "PEER", "SIM"}

var bodyPattern = regexp.MustCompile(`^([1-9][0-9]*) new mesh message\(s\)\. Open MeshBridge to view\.$`)

type osNotification struct {
	ID    uint32   `json:"id"`
	App   string   `json:"app"`
	Texts []string `json:"texts"`
}

const listenerScript = `param([Parameter(Mandatory=$true)][string]$App)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null = [Windows.UI.Notifications.Management.UserNotificationListener, Windows.UI.Notifications, ContentType = WindowsRuntime]
$null = [Windows.UI.Notifications.KnownNotificationBindings, Windows.UI.Notifications, ContentType = WindowsRuntime]
$asTask = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1' })[0]
$l = [Windows.UI.Notifications.Management.UserNotificationListener]::Current
$status = $l.GetAccessStatus()
if ("$status" -ne 'Allowed') { [Console]::Error.WriteLine("notification listener access: $status"); exit 3 }
$task = $asTask.MakeGenericMethod([System.Collections.Generic.IReadOnlyList[Windows.UI.Notifications.UserNotification]]).Invoke($null, @($l.GetNotificationsAsync([Windows.UI.Notifications.NotificationKinds]::Toast)))
$null = $task.Wait(-1)
$out = @()
foreach ($n in $task.Result) {
  $name = ''
  try { $name = $n.AppInfo.DisplayInfo.DisplayName } catch { continue }
  if ($name -ne $App) { continue }
  $texts = @()
  $b = $n.Notification.Visual.GetBinding([Windows.UI.Notifications.KnownNotificationBindings]::ToastGeneric)
  if ($b) { $texts = @($b.GetTextElements() | ForEach-Object { $_.Text }) }
  $out += [pscustomobject]@{ id = [uint32]$n.Id; app = $name; texts = @($texts) }
}
[Console]::Out.Write((ConvertTo-Json -InputObject @($out) -Compress -Depth 4))
`

// osProbe reads the OS state for one executable.
type osProbe struct {
	script, app string
}

func newOSProbe(t *testing.T) *osProbe {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := &osProbe{script: filepath.Join(t.TempDir(), "listener.ps1"), app: filepath.Base(exe)}
	if err = os.WriteFile(p.script, []byte(listenerScript), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// notifications returns what the Windows notification platform holds for
// this executable.
func (p *osProbe) notifications(t *testing.T) []osNotification {
	t.Helper()
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-File", p.script, "-App", p.app)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("notification listener query failed: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	var v []osNotification
	if err = json.Unmarshal(out, &v); err != nil {
		t.Fatalf("listener output: %v: %q", err, out)
	}
	return v
}

// fresh returns notifications not present in before.
func fresh(all []osNotification, before map[uint32]bool) []osNotification {
	var out []osNotification
	for _, n := range all {
		if !before[n.ID] {
			out = append(out, n)
		}
	}
	return out
}

func ids(v []osNotification) map[uint32]bool {
	m := map[uint32]bool{}
	for _, n := range v {
		m[n.ID] = true
	}
	return m
}

// checkContentFree asserts the exact content-free layout and returns the count.
func checkContentFree(t *testing.T, n osNotification) uint64 {
	t.Helper()
	joined := strings.Join(n.Texts, "\n")
	for _, f := range forbidden {
		if strings.Contains(joined, f) {
			t.Fatalf("notification %d contains identifying content %q", n.ID, f)
		}
	}
	if len(n.Texts) != 2 || n.Texts[0] != "MeshBridge" {
		t.Fatalf("unexpected notification layout: %q", n.Texts)
	}
	m := bodyPattern.FindStringSubmatch(n.Texts[1])
	if m == nil {
		t.Fatalf("unexpected notification body: %q", n.Texts[1])
	}
	var c uint64
	fmt.Sscan(m[1], &c)
	return c
}

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")
	procIsWindow            = user32.NewProc("IsWindow")
	procShellNotifyIconRect = shell32.NewProc("Shell_NotifyIconGetRect")
)

// notifyWindows lists the top-level notification windows owned by pid.
func notifyWindows(pid uint32) []uintptr {
	var found []uintptr
	cb := syscall.NewCallback(func(h, _ uintptr) uintptr {
		var owner uint32
		procGetWindowThreadPID.Call(h, uintptr(unsafe.Pointer(&owner)))
		if owner == pid {
			var buf [64]uint16
			n, _, _ := procGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			if syscall.UTF16ToString(buf[:n]) == "MeshBridge Notifications" {
				found = append(found, h)
			}
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return found
}

// iconRegistered asks the shell whether it holds icon (hwnd, 1).
func iconRegistered(hwnd uintptr) bool {
	ident := struct {
		Size uint32
		Wnd  uintptr
		ID   uint32
		GUID [16]byte
	}{Wnd: hwnd, ID: 1}
	ident.Size = uint32(unsafe.Sizeof(ident))
	var rect [4]int32
	hr, _, _ := procShellNotifyIconRect.Call(uintptr(unsafe.Pointer(&ident)), uintptr(unsafe.Pointer(&rect[0])))
	return hr == 0
}

func windowAlive(hwnd uintptr) bool { r, _, _ := procIsWindow.Call(hwnd); return r != 0 }

func eventually(t *testing.T, d time.Duration, what string, ok func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !ok() {
		if time.Now().After(end) {
			t.Fatal("timed out: " + what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// e2eApp is an application with two simulated Meshtastic radios.
type e2eApp struct {
	a *Application
	b *Bridge
}

func openE2EApp(t testing.TB, dir string) *e2eApp {
	a, err := Open(filepath.Join(dir, "messages.json"), filepath.Join(dir, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewBridge(a)
	if err != nil {
		a.Close()
		t.Fatal(err)
	}
	x := &e2eApp{a, b}
	x.call(t, "radios/add", "", `{"id":"`+canaryRadio+`"}`)
	for i, radio := range []string{"default", canaryRadio} {
		x.call(t, "connect", radio, fmt.Sprintf(`{"kind":"simulator","protocol":"meshtastic","address":"%s-%d-%d"}`, canaryAddress, os.Getpid(), i))
	}
	for _, radio := range []string{"default", canaryRadio} {
		end := time.Now().Add(10 * time.Second)
		for {
			var s struct {
				Ready bool `json:"ready"`
			}
			if json.Unmarshal([]byte(x.call(t, "state", radio, "")), &s) == nil && s.Ready {
				break
			}
			if time.Now().After(end) {
				t.Fatal("simulator not ready")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	return x
}

func (x *e2eApp) call(t testing.TB, route, radio, body string) string {
	t.Helper()
	r, err := x.b.Request(route, radio, body)
	if err != nil {
		t.Fatal(route, err)
	}
	return r
}

func (x *e2eApp) arrivals(t testing.TB) uint64 {
	var s struct {
		Arrivals uint64 `json:"arrivals"`
	}
	if err := json.Unmarshal([]byte(x.call(t, "history/unread", "default", "")), &s); err != nil {
		t.Fatal(err)
	}
	return s.Arrivals
}

// receive sends one channel chat on each radio and returns how many incoming
// messages the application archived as a result. The simulator answers each
// post with at least one incoming message (an echo, plus the Chatty peer's
// channel reply), so the exact count is measured once arrivals settle rather
// than assumed; assertions compare OS-side totals against this measurement.
func (x *e2eApp) receive(t testing.TB, radios ...string) uint64 {
	t.Helper()
	before := x.arrivals(t)
	want := before + uint64(len(radios))
	for _, radio := range radios {
		x.call(t, "chat", radio, `{"to":4294967295,"channel":0,"text":"`+canaryText+`"}`)
	}
	end := time.Now().Add(10 * time.Second)
	for x.arrivals(t) < want {
		if time.Now().After(end) {
			t.Fatal("incoming messages not archived")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Settled: no new arrival for 1.5 s.
	last, since := x.arrivals(t), time.Now()
	for time.Since(since) < 1500*time.Millisecond {
		if time.Now().After(end) {
			t.Fatal("incoming messages did not settle")
		}
		time.Sleep(50 * time.Millisecond)
		if n := x.arrivals(t); n != last {
			last, since = n, time.Now()
		}
	}
	return last - before
}

type notifyStatus struct {
	Enabled   bool   `json:"enabled"`
	Submitted uint64 `json:"submitted"`
	LastError string `json:"lastError"`
}

func (x *e2eApp) status(t testing.TB) notifyStatus {
	var s notifyStatus
	if err := json.Unmarshal([]byte(x.call(t, "notifications", "default", "")), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (x *e2eApp) enable(t testing.TB, on bool) notifyStatus {
	var s notifyStatus
	if err := json.Unmarshal([]byte(x.call(t, "notifications/set", "default", fmt.Sprintf(`{"enabled":%t}`, on))), &s); err != nil {
		t.Fatal(err)
	}
	if s.Enabled != on || s.LastError != "" {
		t.Fatalf("notification preference not applied: %+v", s)
	}
	return s
}

func requireE2E(t *testing.T) {
	if os.Getenv(notifyE2EEnv) != "1" {
		t.Skipf("skipped: set %s=1 to show real Windows notifications and verify them from the OS side", notifyE2EEnv)
	}
}

// quiet is longer than two service intervals (1 s), so a pending batch would
// have been submitted.
const quiet = 2500 * time.Millisecond

// The platform withdraws a delivered notification after NIM_DELETE once its
// banner period ends (measured about 6 s after display on Windows 11).
const withdrawWait = 30 * time.Second

func TestWindowsNativeNotificationE2E(t *testing.T) {
	requireE2E(t)
	probe := newOSProbe(t)
	before := ids(probe.notifications(t))
	pid := uint32(os.Getpid())
	if w := notifyWindows(pid); len(w) != 0 {
		t.Fatal("notification window exists before the application starts")
	}
	x := openE2EApp(t, t.TempDir())
	closed := false
	defer func() {
		if !closed {
			x.a.Close()
		}
	}()

	t.Log("opt-out (default): arrivals on both radios produce no OS notification and no icon")
	if s := x.status(t); s.Enabled {
		t.Fatal("notifications enabled by default")
	}
	x.receive(t, "default", canaryRadio)
	time.Sleep(quiet)
	if w := notifyWindows(pid); len(w) != 0 {
		t.Fatal("notification-area window created while disabled")
	}
	if n := fresh(probe.notifications(t), before); len(n) != 0 {
		t.Fatalf("OS notification shown while disabled: %d", len(n))
	}

	t.Log("opt-in: icon registered with the shell; earlier arrivals are not replayed")
	x.enable(t, true)
	w := notifyWindows(pid)
	if len(w) != 1 || !iconRegistered(w[0]) {
		t.Fatalf("notification-area icon not registered with the shell (windows=%d)", len(w))
	}
	hwnd := w[0]
	time.Sleep(quiet)
	if n := fresh(probe.notifications(t), before); len(n) != 0 {
		t.Fatal("pre-enable arrivals replayed")
	}

	t.Log("all-radio unread: one arrival on each radio is reported as a content-free count")
	got := x.receive(t, "default", canaryRadio)
	if got < 2 {
		t.Fatalf("expected at least one arrival per radio, got %d", got)
	}
	var shown []osNotification
	eventually(t, 15*time.Second, fmt.Sprintf("OS notification for %d arrivals", got), func() bool {
		shown = fresh(probe.notifications(t), before)
		var total uint64
		for _, n := range shown {
			total += checkContentFree(t, n)
		}
		return total == got
	})
	for _, n := range shown {
		t.Logf("OS notification %d from %q: %q", n.ID, n.App, n.Texts)
	}
	if s := x.status(t); !s.Enabled || s.Submitted != got || s.LastError != "" {
		t.Fatalf("status after submission: %+v", s)
	}

	t.Log("opt-out: disabling removes icon, window and the delivered notifications; later arrivals are silent")
	x.enable(t, false)
	if iconRegistered(hwnd) || windowAlive(hwnd) || len(notifyWindows(pid)) != 0 {
		t.Fatal("icon or window survived disable")
	}
	eventually(t, withdrawWait, "notifications withdrawn after disable", func() bool {
		return len(fresh(probe.notifications(t), before)) == 0
	})
	x.receive(t, canaryRadio)
	time.Sleep(quiet)
	if n := fresh(probe.notifications(t), before); len(n) != 0 || len(notifyWindows(pid)) != 0 {
		t.Fatal("notification shown after disable")
	}

	t.Log("shutdown: application Close removes the icon and the delivered notification")
	x.enable(t, true)
	w = notifyWindows(pid)
	if len(w) != 1 || !iconRegistered(w[0]) {
		t.Fatal("icon not registered after re-enable")
	}
	hwnd = w[0]
	again := x.receive(t, "default")
	eventually(t, 15*time.Second, "OS notification after re-enable", func() bool {
		var total uint64
		for _, n := range fresh(probe.notifications(t), before) {
			total += checkContentFree(t, n)
		}
		return total == again
	})
	if err := x.a.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	if iconRegistered(hwnd) || windowAlive(hwnd) {
		t.Fatal("icon or window survived application shutdown")
	}
	eventually(t, withdrawWait, "notifications withdrawn after shutdown", func() bool {
		return len(fresh(probe.notifications(t), before)) == 0
	})
	if _, err := x.b.Request("notifications/set", "default", `{"enabled":true}`); err == nil {
		t.Fatal("enable accepted after shutdown")
	}
}

// TestWindowsNativeNotificationProcessExit runs the application in a child
// process that shows a notification and then exits, either after a normal
// shutdown (Close) or abruptly (os.Exit, no cleanup, as when the process is
// killed). The parent then checks from the OS side that the shell reports no
// icon for the child's window and the platform withdraws the notification.
func TestWindowsNativeNotificationProcessExit(t *testing.T) {
	requireE2E(t)
	for _, mode := range []string{"close", "abrupt"} {
		t.Run(mode, func(t *testing.T) { processExit(t, mode) })
	}
}

func processExit(t *testing.T, mode string) {
	probe := newOSProbe(t)
	before := ids(probe.notifications(t))
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestWindowsNotificationHelperProcess$", "-test.v")
	cmd.Env = append(os.Environ(), notifyHelperEnv+"="+t.TempDir(), notifyHelperModeEnv+"="+mode)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	lines := bufio.NewScanner(stdout)
	var submitted uint64
	for {
		if !lines.Scan() {
			t.Fatalf("helper ended before HELPER-SUBMITTED: %v", lines.Err())
		}
		if _, err := fmt.Sscanf(strings.TrimSpace(lines.Text()), "HELPER-SUBMITTED %d", &submitted); err == nil && submitted > 0 {
			break
		}
	}
	w := notifyWindows(uint32(cmd.Process.Pid))
	if len(w) != 1 || !iconRegistered(w[0]) {
		t.Fatal("child notification icon not registered")
	}
	hwnd := w[0]
	eventually(t, 15*time.Second, "child OS notification", func() bool {
		var total uint64
		for _, n := range fresh(probe.notifications(t), before) {
			total += checkContentFree(t, n)
		}
		return total == submitted
	})
	fmt.Fprintln(stdin, "exit")
	go func() {
		for lines.Scan() {
		}
	}()
	if err = cmd.Wait(); err != nil {
		t.Fatal("helper:", err)
	}
	if iconRegistered(hwnd) || windowAlive(hwnd) {
		t.Fatal("icon leaked after the process exited")
	}
	start := time.Now()
	eventually(t, 2*withdrawWait, "child notifications withdrawn after exit", func() bool {
		return len(fresh(probe.notifications(t), before)) == 0
	})
	t.Logf("%s exit: shell reports no icon; notification withdrawn %.0f s after exit", mode, time.Since(start).Seconds())
}

// TestWindowsNotificationHelperProcess is the child of
// TestWindowsNativeNotificationProcessExit; it does nothing otherwise.
func TestWindowsNotificationHelperProcess(t *testing.T) {
	dir := os.Getenv(notifyHelperEnv)
	if dir == "" {
		t.Skip("helper process only")
	}
	x := openE2EApp(t, dir)
	x.enable(t, true)
	got := x.receive(t, canaryRadio)
	end := time.Now().Add(10 * time.Second)
	for x.status(t).Submitted < got {
		if time.Now().After(end) {
			x.a.Close()
			t.Fatal(errors.New("notification not submitted"))
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Printf("HELPER-SUBMITTED %d\n", got)
	bufio.NewReader(os.Stdin).ReadString('\n')
	if os.Getenv(notifyHelperModeEnv) == "abrupt" {
		os.Exit(0) // no deferred cleanup, no Close
	}
	if err := x.a.Close(); err != nil {
		t.Fatal(err)
	}
}
