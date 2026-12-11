package firmware_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	fw "github.com/rbenzing/meshbridge/internal/firmware"
	"github.com/rbenzing/meshbridge/internal/firmware/firmwaresim"
)

var fastTimeouts = fw.Timeouts{
	Command: 300 * time.Millisecond, Sync: 60 * time.Millisecond, ConnectAttempts: 2,
	ManualSync: 600 * time.Millisecond, ErasePerMB: 2 * time.Second, MD5PerMB: time.Second,
	VolumeObserve: 400 * time.Millisecond,
}

type memRecorder struct {
	mu   sync.Mutex
	outs []fw.Outcome
	err  error
}

func (r *memRecorder) RecordFirmwareJob(o fw.Outcome) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outs = append(r.outs, o)
	return r.err
}

func (r *memRecorder) all() []fw.Outcome {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]fw.Outcome(nil), r.outs...)
}

func newManager(rec fw.Recorder) *fw.Manager {
	return fw.NewManager(fw.Options{Recorder: rec, Timeouts: fastTimeouts, Now: func() time.Time { return testNow }})
}

// heltecDevice returns a simulated 8 MB board running an older firmware with
// the heltec-v3 partition table and boot_app0 OTA data (boots app0).
func heltecDevice(chip firmwaresim.Chip, f firmwaresim.Faults) *firmwaresim.ROM {
	r := firmwaresim.NewROM(chip, 8<<20, f)
	prepare(r)
	return r
}

func prepare(r *firmwaresim.ROM) {
	r.SetFlash(fw.PartitionTableOffset, firmwaresim.PartitionTable(firmwaresim.Heltec8MB()))
	r.SetFlash(0xE000, firmwaresim.OTAEntry(1))
	r.SetFlash(0x10000, firmwaresim.ESPImage(9, 3, []byte("old firmware"), true))
	r.SetFlash(0x670000, []byte("settings and keys"))
}

func run(t *testing.T, m *fw.Manager, p fw.Plan, a *fw.Artifacts, ep fw.Endpoint) fw.Status {
	t.Helper()
	id, err := m.Start(p, p.Digest(), a, ep)
	if err != nil {
		t.Fatal(err)
	}
	return wait(t, m, id)
}

func wait(t *testing.T, m *fw.Manager, id string) fw.Status {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := m.Wait(ctx, id)
	if err != nil {
		t.Fatalf("job did not finish: %v (%+v)", err, st)
	}
	return st
}

func within(rs []firmwaresim.Region, start, end uint32) bool {
	for _, r := range rs {
		if r.Offset < start || uint64(r.Offset)+uint64(r.Size) > uint64(end) {
			return false
		}
	}
	return true
}

func TestESPUpdateSucceedsAndTouchesOnlyApp(t *testing.T) {
	for _, tc := range []struct {
		chip    string
		simChip firmwaresim.Chip
	}{{fw.ChipESP32S3, firmwaresim.ESP32S3}, {fw.ChipESP32, firmwaresim.ESP32}} {
		r := espRelease(tc.chip, fw.ProjectMeshtastic)
		p := mustPlan(t, planRequest(t, r, fw.KindUpdate))
		dev := heltecDevice(tc.simChip, firmwaresim.Faults{})
		rec := &memRecorder{}
		m := newManager(rec)
		st := run(t, m, p, r.artifacts(t), fw.Endpoint{Port: dev})
		if st.State != fw.StateSucceeded || st.BytesWritten != st.TotalBytes || st.TotalBytes == 0 {
			t.Fatalf("%s: %+v", tc.chip, st)
		}
		app := r.files["firmware-heltec-v3-2.7.26.54e0d8d.bin"]
		if !bytes.Equal(dev.Flash(0x10000, len(app)), app) {
			t.Fatalf("%s: application not written", tc.chip)
		}
		if !within(dev.Erases(), 0x10000, 0x340000) || !within(dev.Writes(), 0x10000, 0x340000) || len(dev.Erases()) != 1 {
			t.Fatalf("%s: update touched flash outside app0: erases %v writes %v", tc.chip, dev.Erases(), dev.Writes())
		}
		if string(dev.Flash(0x670000, 17)) != "settings and keys" {
			t.Fatalf("%s: settings partition changed", tc.chip)
		}
		if got := dev.Boots(); !slices.Equal(got, []string{"download", "app"}) {
			t.Fatalf("%s: boots %v", tc.chip, got)
		}
		if !dev.Closed() {
			t.Fatalf("%s: port not closed", tc.chip)
		}
		if st.Bootloader == nil || st.Bootloader.Chip != tc.chip || st.Bootloader.FlashBytes != 8<<20 || st.Bootloader.BootPartition != "app0" {
			t.Fatalf("%s: bootloader report %+v", tc.chip, st.Bootloader)
		}
		if !strings.Contains(st.DeviceState, "verified by MD5") || !strings.Contains(st.DeviceState, "has not observed") {
			t.Fatalf("%s: device state %q", tc.chip, st.DeviceState)
		}
		ops := dev.Ops()
		if slices.Contains(ops, 0xD0) || slices.Contains(ops, 0x05) {
			t.Fatalf("%s: stub or RAM upload commands sent: % x", tc.chip, ops)
		}
		if outs := rec.all(); len(outs) != 1 || outs[0].State != fw.StateSucceeded || outs[0].PlanDigest != p.Digest() {
			t.Fatalf("%s: recorder %+v", tc.chip, outs)
		}
		js, _ := json.Marshal(st)
		if strings.Contains(string(js), "MAC") || strings.Contains(strings.ToLower(string(js)), "serial number") {
			t.Fatalf("status leaks identifiers: %s", js)
		}
		wantLines := []string{"DTR=0", "RTS=1", "DTR=0", "DTR=1", "RTS=0", "DTR=1", "DTR=0", "RTS=1", "DTR=0", "RTS=0", "DTR=0"}
		if got := dev.Lines(); !slices.Equal(got, wantLines) {
			t.Fatalf("%s: line sequence %v, want %v (esp-pylib classic reset then hard reset)", tc.chip, got, wantLines)
		}
		if tc.chip == fw.ChipESP32 && !slices.Equal(dev.Attach(), []uint32{0}) {
			t.Fatalf("ESP32 attach %v", dev.Attach())
		}
		if !slices.Equal(dev.Params(), []uint32{8 << 20}) {
			t.Fatalf("%s: SPI params %v", tc.chip, dev.Params())
		}
	}
}

func TestESPFullInstallWritesEveryRegion(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	p := mustPlan(t, planRequest(t, r, fw.KindFullInstall))
	dev := firmwaresim.NewROM(firmwaresim.ESP32S3, 8<<20, firmwaresim.Faults{})
	dev.SetFlash(0x9000, []byte("nvs wifi credentials"))
	st := run(t, newManager(nil), p, r.artifacts(t), fw.Endpoint{Port: dev})
	if st.State != fw.StateSucceeded || len(st.Verified) != 3 {
		t.Fatalf("%+v", st)
	}
	for name, off := range map[string]int{"firmware-heltec-v3-2.7.26.54e0d8d.factory.bin": 0, "mt-esp32s3-ota.bin": 0x340000, "littlefs-heltec-v3-2.7.26.54e0d8d.bin": 0x670000} {
		if !bytes.Equal(dev.Flash(off, len(r.files[name])), r.files[name]) {
			t.Fatalf("%s not written", name)
		}
	}
	if bytes.Equal(dev.Flash(0x9000, 20), []byte("nvs wifi credentials")) {
		t.Fatal("full install was expected to overwrite NVS")
	}
	// A full install needs no device partition table (it writes one).
	if slices.Contains(dev.Ops(), 0x0E) {
		t.Fatal("full install read the old partition table")
	}
}

func TestESPUSBSerialJTAGAndManualAndBaud(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	req := planRequest(t, r, fw.KindUpdate)
	req.Port.USBVID, req.Port.USBPID = "303A", "1001"
	req.Baud = 460800
	p := mustPlan(t, req)
	dev := firmwaresim.NewUSBJTAG(8<<20, firmwaresim.Faults{})
	prepare(dev)
	st := run(t, newManager(nil), p, r.artifacts(t), fw.Endpoint{Port: dev})
	if st.State != fw.StateSucceeded {
		t.Fatalf("%+v", st)
	}
	regs := dev.RegWrites()
	for _, a := range []uint32{0x600080B0, 0x60008098, 0x600080B8, 0x600080B4, 0x6000812C} {
		if !slices.Contains(regs, a) {
			t.Fatalf("USB-Serial-JTAG: register %#x not written (watchdog disable / force-download clear): %x", a, regs)
		}
	}
	if !slices.Equal(dev.Bauds(), []int{460800}) || !slices.Equal(dev.Boots(), []string{"download", "app"}) {
		t.Fatalf("bauds %v boots %v", dev.Bauds(), dev.Boots())
	}

	// Manual mode: the operator has already put the board in download mode.
	req = planRequest(t, r, fw.KindUpdate)
	req.Reset = fw.ResetManual
	p = mustPlan(t, req)
	dev = heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{})
	operatorEntersDownloadMode(dev)
	before := len(dev.Lines())
	st = run(t, newManager(nil), p, r.artifacts(t), fw.Endpoint{Port: dev})
	if st.State != fw.StateSucceeded || len(dev.Lines()) != before {
		t.Fatalf("manual mode changed lines or failed: %+v %v", st, dev.Lines()[before:])
	}
	if !strings.Contains(st.DeviceState, "Press the device's RESET") || !dev.InDownloadMode() {
		t.Fatalf("manual mode must leave the reset to the operator: %q", st.DeviceState)
	}
}

func operatorEntersDownloadMode(dev *firmwaresim.ROM) {
	dev.SetDTR(false)
	dev.SetRTS(true)
	time.Sleep(10 * time.Millisecond)
	dev.SetDTR(true)
	dev.SetRTS(false)
	time.Sleep(80 * time.Millisecond) // keep BOOT held past the strapping sample
	dev.SetDTR(false)
}

func TestESPRefusalsWriteNothing(t *testing.T) {
	s3 := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	otherTable := firmwaresim.Heltec8MB()
	otherTable[2].Size = 0x300000
	cases := []struct {
		name      string
		dev       func() *firmwaresim.ROM
		state     fw.State
		code      fw.Code
		resetBack bool // the device must end up running its previous firmware
	}{
		{"no sync", func() *firmwaresim.ROM { return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{NoSync: true}) }, fw.StateFailed, fw.CodeNoSync, true},
		{"reset lines ignored", func() *firmwaresim.ROM {
			return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{IgnoreReset: true})
		}, fw.StateFailed, fw.CodeNoSync, false},
		{"stub answered", func() *firmwaresim.ROM {
			return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{StubAnswers: true})
		}, fw.StateRefused, fw.CodeChipUnsupported, true},
		{"unsupported chip", func() *firmwaresim.ROM { return heltecDevice(firmwaresim.ESP32C3, firmwaresim.Faults{}) }, fw.StateRefused, fw.CodeChipUnsupported, true},
		{"wrong chip", func() *firmwaresim.ROM { return heltecDevice(firmwaresim.ESP32, firmwaresim.Faults{}) }, fw.StateRefused, fw.CodeChipMismatch, true},
		{"flash too small", func() *firmwaresim.ROM {
			return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{FlashID: 0x1640EF})
		}, fw.StateRefused, fw.CodeFlashTooSmall, true},
		{"flash unknown", func() *firmwaresim.ROM {
			return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{FlashID: 0xFFFFFF})
		}, fw.StateRefused, fw.CodeFlashUnknown, true},
		{"flash too large", func() *firmwaresim.ROM {
			return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{FlashID: 0x1940EF})
		}, fw.StateRefused, fw.CodeFlashTooLarge, true},
		{"secure boot", func() *firmwaresim.ROM {
			return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{SecureBoot: true})
		}, fw.StateRefused, fw.CodeSecureBoot, true},
		{"flash encryption", func() *firmwaresim.ROM {
			return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{FlashEncryption: true})
		}, fw.StateRefused, fw.CodeFlashEncryption, true},
		{"secure download", func() *firmwaresim.ROM {
			return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{SecureDownload: true})
		}, fw.StateRefused, fw.CodeSecureDownload, true},
		{"partition table differs", func() *firmwaresim.ROM {
			d := heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{})
			d.SetFlash(fw.PartitionTableOffset, firmwaresim.PartitionTable(otherTable))
			return d
		}, fw.StateRefused, fw.CodePartitionTable, true},
		{"no partition table", func() *firmwaresim.ROM { return firmwaresim.NewROM(firmwaresim.ESP32S3, 8<<20, firmwaresim.Faults{}) }, fw.StateRefused, fw.CodePartitionTable, true},
		{"boots app1", func() *firmwaresim.ROM {
			d := heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{})
			d.SetFlash(0xE000, firmwaresim.OTAEntry(2))
			return d
		}, fw.StateRefused, fw.CodeBootSlot, true},
		{"slow device", func() *firmwaresim.ROM {
			return heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{Delay: time.Second, DelayOp: 0x0E})
		}, fw.StateFailed, fw.CodeDeviceTimeout, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := mustPlan(t, planRequest(t, s3, fw.KindUpdate))
			dev := tc.dev()
			st := run(t, newManager(nil), p, s3.artifacts(t), fw.Endpoint{Port: dev})
			if st.State != tc.state || st.Code != tc.code {
				t.Fatalf("got %s/%s (%s), want %s/%s", st.State, st.Code, st.Detail, tc.state, tc.code)
			}
			if len(dev.Erases()) != 0 || len(dev.Writes()) != 0 || st.BytesWritten != 0 {
				t.Fatalf("refusal wrote to flash: %v %v", dev.Erases(), dev.Writes())
			}
			if !strings.HasPrefix(st.DeviceState, "Nothing") {
				t.Fatalf("device state %q", st.DeviceState)
			}
			if tc.resetBack {
				if b := dev.Boots(); len(b) == 0 || b[len(b)-1] != "app" {
					t.Fatalf("device not reset back to its firmware: boots %v", b)
				}
			}
		})
	}
}

func TestESPWriteFaults(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	cases := []struct {
		name     string
		f        firmwaresim.Faults
		code     fw.Code
		dataOps  int    // FLASH_DATA commands sent (no retries)
		contains string // in the device-state description
	}{
		{"checksum error on block 3", firmwaresim.Faults{ChecksumErrorAt: 3}, fw.CodeROMError, 3, "being erased and written"},
		{"link dropped after block 2", firmwaresim.Faults{DropAfter: 2}, fw.CodeLinkLost, 2, "being erased and written"},
		{"silent after block 2", firmwaresim.Faults{SilentAfter: 2}, fw.CodeDeviceTimeout, 3, "being erased and written"},
		{"corrupted block", firmwaresim.Faults{CorruptAt: 2}, fw.CodeVerifyMismatch, 5, "Read-back verification failed"},
		{"md5 mismatch", firmwaresim.Faults{MD5Mismatch: true}, fw.CodeVerifyMismatch, 5, "Read-back verification failed"},
		{"power loss before verify", firmwaresim.Faults{SilentOnMD5: true}, fw.CodeDeviceTimeout, 5, "verification did not complete"},
		{"slow flash data", firmwaresim.Faults{Delay: time.Second, DelayOp: 0x03}, fw.CodeDeviceTimeout, 1, "being erased and written"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := mustPlan(t, planRequest(t, r, fw.KindUpdate))
			dev := heltecDevice(firmwaresim.ESP32S3, tc.f)
			st := run(t, newManager(nil), p, r.artifacts(t), fw.Endpoint{Port: dev})
			if st.State != fw.StateFailed || st.Code != tc.code {
				t.Fatalf("got %s/%s (%s)", st.State, st.Code, st.Detail)
			}
			n := 0
			for _, op := range dev.Ops() {
				if op == 0x03 {
					n++
				}
			}
			if n != tc.dataOps {
				t.Fatalf("FLASH_DATA sent %d times, want %d (a failed write must not be retried)", n, tc.dataOps)
			}
			if !strings.Contains(st.DeviceState, tc.contains) || !strings.Contains(st.DeviceState, "recovered over USB") {
				t.Fatalf("device state %q", st.DeviceState)
			}
			if len(st.Recovery) < 3 || !strings.Contains(strings.Join(st.Recovery, " "), "hold BOOT") {
				t.Fatalf("recovery steps %v", st.Recovery)
			}
			if b := dev.Boots(); len(b) != 1 {
				t.Fatalf("a failed write must not reset the device into a broken image: boots %v", b)
			}
			if !within(dev.Erases(), 0x10000, 0x340000) {
				t.Fatalf("erased outside app0: %v", dev.Erases())
			}
		})
	}
}

// hookPort runs fn the first time a command with opcode op is written.
type hookPort struct {
	*firmwaresim.ROM
	op   byte
	once sync.Once
	fn   func()
}

func (h *hookPort) Write(p []byte) (int, error) {
	if len(p) >= 3 && p[0] == 0xC0 && p[1] == 0 && p[2] == h.op {
		h.once.Do(h.fn)
	}
	return h.ROM.Write(p)
}

func TestESPCancellationAtEachPhase(t *testing.T) {
	cases := []struct {
		name  string
		kind  fw.Kind
		op    byte
		state fw.State
		check func(t *testing.T, st fw.Status, dev *firmwaresim.ROM)
	}{
		{"during sync", fw.KindUpdate, 0x08, fw.StateCancelled, nothingWritten},
		{"during chip detection", fw.KindUpdate, 0x14, fw.StateCancelled, nothingWritten},
		{"during flash attach", fw.KindUpdate, 0x0D, fw.StateCancelled, nothingWritten},
		{"during device validation", fw.KindUpdate, 0x0E, fw.StateCancelled, nothingWritten},
		{"during the only region", fw.KindUpdate, 0x03, fw.StateSucceeded, func(t *testing.T, st fw.Status, dev *firmwaresim.ROM) {
			if !st.CancelRequested || st.BytesWritten != st.TotalBytes {
				t.Fatalf("a region in progress must be completed: %+v", st)
			}
		}},
		{"during verification", fw.KindUpdate, 0x13, fw.StateSucceeded, func(t *testing.T, st fw.Status, dev *firmwaresim.ROM) {}},
		{"during the first of three regions", fw.KindFullInstall, 0x03, fw.StateCancelled, func(t *testing.T, st fw.Status, dev *firmwaresim.ROM) {
			if len(st.Verified) != 1 || len(dev.Erases()) != 1 || !strings.Contains(st.DeviceState, "Not written") {
				t.Fatalf("cancel after region 1: %+v erases %v", st, dev.Erases())
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
			p := mustPlan(t, planRequest(t, r, tc.kind))
			sim := heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{})
			if tc.kind == fw.KindFullInstall {
				sim = firmwaresim.NewROM(firmwaresim.ESP32S3, 8<<20, firmwaresim.Faults{})
			}
			m := newManager(nil)
			ids := make(chan string, 1)
			dev := &hookPort{ROM: sim, op: tc.op, fn: func() {
				id := <-ids
				ids <- id
				if err := m.Cancel(id); err != nil {
					t.Error(err)
				}
			}}
			id, err := m.Start(p, p.Digest(), r.artifacts(t), fw.Endpoint{Port: dev})
			if err != nil {
				t.Fatal(err)
			}
			ids <- id
			st := wait(t, m, id)
			if st.State != tc.state {
				t.Fatalf("got %s (%s) %q", st.State, st.Detail, st.DeviceState)
			}
			tc.check(t, st, sim)
		})
	}
}

func nothingWritten(t *testing.T, st fw.Status, dev *firmwaresim.ROM) {
	t.Helper()
	if len(dev.Erases()) != 0 || !strings.HasPrefix(st.DeviceState, "Nothing was erased") || st.Code != fw.CodeCancelled {
		t.Fatalf("%+v erases %v", st, dev.Erases())
	}
	if b := dev.Boots(); b[len(b)-1] != "app" {
		t.Fatalf("not reset to the previous firmware: %v", b)
	}
}

func TestManagerStartGuards(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	p := mustPlan(t, planRequest(t, r, fw.KindUpdate))
	art := r.artifacts(t)
	m := newManager(nil)
	dev := heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{})
	_, err := m.Start(p, "sha256:"+strings.Repeat("0", 64), art, fw.Endpoint{Port: dev})
	wantCode(t, err, fw.CodePlanDigest)
	_, err = m.Start(p, "", art, fw.Endpoint{Port: dev})
	wantCode(t, err, fw.CodePlanDigest)
	other := withFile(r, fw.RoleApp, firmwaresim.ESPImage(9, 3, []byte("a different application"), true))
	_, err = m.Start(p, p.Digest(), other.artifacts(t), fw.Endpoint{Port: dev})
	wantCode(t, err, fw.CodeArtifactMismatch)
	_, err = m.Start(p, p.Digest(), art, fw.Endpoint{})
	wantCode(t, err, fw.CodeUnsupportedTransport)
	_, err = m.Start(p, p.Digest(), art, fw.Endpoint{Port: dev, Volume: firmwaresim.NewUF2Volume("", 0, false)})
	wantCode(t, err, fw.CodeUnsupportedTransport)
	stale := fw.NewManager(fw.Options{Timeouts: fastTimeouts, Now: func() time.Time { return testNow.Add(time.Hour) }})
	_, err = stale.Start(p, p.Digest(), art, fw.Endpoint{Port: dev})
	wantCode(t, err, fw.CodeIdentityStale)
	if len(dev.Lines()) != 0 || dev.Closed() {
		t.Fatal("a refused Start touched or closed the caller's port")
	}

	// One job per port: a second Start on the same port is refused while the
	// first runs, and accepted once it has finished.
	slow := heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{Delay: 100 * time.Millisecond, DelayOp: 0x03})
	id, err := m.Start(p, p.Digest(), art, fw.Endpoint{Port: slow})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Start(p, p.Digest(), art, fw.Endpoint{Port: dev})
	wantCode(t, err, fw.CodePortBusy)
	if runtime.GOOS == "windows" {
		lower := p
		lower.Port.Address = "com7"
		_, err := m.Start(lower, lower.Digest(), art, fw.Endpoint{Port: dev})
		wantCode(t, err, fw.CodePortBusy) // COM port names are case-insensitive
	}
	if st := wait(t, m, id); st.State != fw.StateSucceeded {
		t.Fatalf("%+v", st)
	}
	if st, ok := m.Status(id); !ok || st.State != fw.StateSucceeded {
		t.Fatal("status not retained")
	}
	id2, err := m.Start(p, p.Digest(), art, fw.Endpoint{Port: dev})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, m, id2)
	if js := m.Jobs(); len(js) < 2 {
		t.Fatalf("jobs %d", len(js))
	}
	m.Close()
	_, err = m.Start(p, p.Digest(), art, fw.Endpoint{Port: heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{})})
	wantCode(t, err, fw.CodeManagerClosed)
	if err := m.Cancel("nope"); err == nil {
		t.Fatal("cancel of an unknown job")
	}
}

func TestRecorderFailureIsVisible(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	p := mustPlan(t, planRequest(t, r, fw.KindUpdate))
	rec := &memRecorder{err: errors.New("audit store unavailable")}
	st := run(t, newManager(rec), p, r.artifacts(t), fw.Endpoint{Port: heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{})})
	if st.RecordError != "audit store unavailable" || len(rec.all()) != 1 {
		t.Fatalf("%+v", st)
	}
}

func TestStatusPollingDuringWrite(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	p := mustPlan(t, planRequest(t, r, fw.KindUpdate))
	m := newManager(nil)
	dev := heltecDevice(firmwaresim.ESP32S3, firmwaresim.Faults{Delay: 40 * time.Millisecond, DelayOp: 0x03})
	id, err := m.Start(p, p.Digest(), r.artifacts(t), fw.Endpoint{Port: dev})
	if err != nil {
		t.Fatal(err)
	}
	sawWriting := false
	var last int64
	for {
		st, _ := m.Status(id)
		if st.BytesWritten < last {
			t.Fatal("progress went backwards")
		}
		last = st.BytesWritten
		if st.Phase == fw.PhaseWriting && st.BytesWritten > 0 && st.BytesWritten < st.TotalBytes {
			sawWriting = true
		}
		if st.State.Terminal() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !sawWriting {
		t.Fatal("never observed partial progress while writing")
	}
}
