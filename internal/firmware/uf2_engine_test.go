package firmware_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	fw "github.com/rbenzing/meshbridge/internal/firmware"
	"github.com/rbenzing/meshbridge/internal/firmware/firmwaresim"
)

func uf2Volume(r release, detach bool) *firmwaresim.UF2Volume {
	u := r.m.Target.UF2
	return firmwaresim.NewUF2Volume(firmwaresim.InfoUF2("Test Board", u.BoardID), u.FamilyID, detach)
}

func TestUF2CopySucceedsWithoutOverClaiming(t *testing.T) {
	for _, chip := range []string{fw.ChipNRF52840, fw.ChipRP2040} {
		r := uf2Release(chip)
		p := mustPlan(t, planRequest(t, r, ""))
		vol := uf2Volume(r, true)
		rec := &memRecorder{}
		st := run(t, newManager(rec), p, r.artifacts(t), fw.Endpoint{Volume: vol})
		if st.State != fw.StateCopied || st.BytesWritten != st.TotalBytes {
			t.Fatalf("%s: %+v", chip, st)
		}
		data := r.files[r.m.Files[0].Name]
		if !bytes.Equal(vol.Data("FIRMWARE.UF2"), data) || vol.Accepted() != len(data)/512 {
			t.Fatalf("%s: copy incomplete", chip)
		}
		if !strings.Contains(st.DeviceState, "detached") || !strings.Contains(st.DeviceState, "cannot read") {
			t.Fatalf("%s: device state over-claims or omits limits: %q", chip, st.DeviceState)
		}
		if strings.Contains(strings.ToLower(st.DeviceState), "verified") {
			t.Fatalf("%s: UF2 result must not claim verification: %q", chip, st.DeviceState)
		}
		if outs := rec.all(); len(outs) != 1 || outs[0].State != fw.StateCopied || outs[0].Port != "uf2-volume" {
			t.Fatalf("%s: outcome %+v", chip, outs)
		}
	}
}

func TestUF2VolumeStillPresent(t *testing.T) {
	r := uf2Release(fw.ChipNRF52840)
	p := mustPlan(t, planRequest(t, r, ""))
	vol := uf2Volume(r, false)
	vol.FailSync(errors.New("device not ready"))
	st := run(t, newManager(nil), p, r.artifacts(t), fw.Endpoint{Volume: vol})
	if st.State != fw.StateCopied || !strings.Contains(st.DeviceState, "still present") || !strings.Contains(st.DeviceState, "Flushing reported an error") {
		t.Fatalf("%+v", st)
	}
}

func TestUF2Refusals(t *testing.T) {
	r := uf2Release(fw.ChipNRF52840)
	cases := map[string]struct {
		vol  func() *firmwaresim.UF2Volume
		code fw.Code
	}{
		"other board": {func() *firmwaresim.UF2Volume {
			return firmwaresim.NewUF2Volume(firmwaresim.InfoUF2("Other", "nRF52840-Other-v2"), fw.FamilyNRF52840, true)
		}, fw.CodeUF2Board},
		"not a bootloader": {func() *firmwaresim.UF2Volume {
			return firmwaresim.NewUF2Volume("Kingston USB stick\r\n", fw.FamilyNRF52840, true)
		}, fw.CodeVolumeNotBootloader},
		"volume gone": {func() *firmwaresim.UF2Volume {
			v := uf2Volume(r, true)
			v.Detach()
			return v
		}, fw.CodeVolumeUnreadable},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := mustPlan(t, planRequest(t, r, ""))
			vol := tc.vol()
			st := run(t, newManager(nil), p, r.artifacts(t), fw.Endpoint{Volume: vol})
			if st.State != fw.StateRefused || st.Code != tc.code || !strings.HasPrefix(st.DeviceState, "Nothing was copied") {
				t.Fatalf("%+v", st)
			}
			if vol.Data("FIRMWARE.UF2") != nil {
				t.Fatal("refusal copied data")
			}
		})
	}
	p := mustPlan(t, planRequest(t, r, ""))
	vol := uf2Volume(r, true)
	vol.FailCreate(errors.New("read-only file system"))
	st := run(t, newManager(nil), p, r.artifacts(t), fw.Endpoint{Volume: vol})
	if st.State != fw.StateFailed || st.Code != fw.CodeVolumeWrite || !strings.HasPrefix(st.DeviceState, "Nothing was copied") {
		t.Fatalf("%+v", st)
	}
}

func TestUF2InterruptedAndCancelledCopy(t *testing.T) {
	r := uf2Release(fw.ChipNRF52840)
	p := mustPlan(t, planRequest(t, r, ""))
	vol := uf2Volume(r, true)
	vol.FailWritesAfter(1024)
	st := run(t, newManager(nil), p, r.artifacts(t), fw.Endpoint{Volume: vol})
	if st.State != fw.StateFailed || st.Code != fw.CodeVolumeWrite || !strings.Contains(st.DeviceState, "stopped after 2 of") || len(st.Recovery) == 0 {
		t.Fatalf("%+v", st)
	}

	// Cancel after the first chunk: the copy stops between chunks.
	big := uf2Release(fw.ChipNRF52840)
	data := firmwaresim.UF2(fw.FamilyNRF52840, 0x26000, bytes.Repeat([]byte{1}, 256*200))
	big = withFile(big, fw.RoleUF2App, data)
	p = mustPlan(t, planRequest(t, big, ""))
	m := newManager(nil)
	ids := make(chan string, 1)
	cv := &cancelVolume{UF2Volume: uf2Volume(big, true)}
	cv.onWrite = func() {
		id := <-ids
		ids <- id
		m.Cancel(id)
	}
	id, err := m.Start(p, p.Digest(), big.artifacts(t), fw.Endpoint{Volume: cv})
	if err != nil {
		t.Fatal(err)
	}
	ids <- id
	st = wait(t, m, id)
	if st.State != fw.StateCancelled || st.BytesWritten != 64*512 || !strings.Contains(st.DeviceState, "partly overwritten") {
		t.Fatalf("%+v", st)
	}
}

type cancelVolume struct {
	*firmwaresim.UF2Volume
	once    sync.Once
	onWrite func()
}

func (c *cancelVolume) Create(name string) (fw.VolumeFile, error) {
	f, err := c.UF2Volume.Create(name)
	if err != nil {
		return nil, err
	}
	return &cancelFile{VolumeFile: f, c: c}, nil
}

type cancelFile struct {
	fw.VolumeFile
	c *cancelVolume
}

func (f *cancelFile) Write(p []byte) (int, error) {
	n, err := f.VolumeFile.Write(p)
	f.c.once.Do(f.c.onWrite)
	return n, err
}

func TestDirVolume(t *testing.T) {
	dir := t.TempDir()
	v := fw.DirVolume{Root: dir}
	if ok, _ := v.InfoPresent(); ok {
		t.Fatal("empty dir reported as bootloader")
	}
	if _, err := v.ReadInfo(); err == nil {
		t.Fatal("missing INFO_UF2.TXT read")
	}
	if err := os.WriteFile(filepath.Join(dir, "info_uf2.txt"), []byte("UF2 Bootloader v3.0\r\nModel: Raspberry Pi RP2\r\nBoard-ID: RPI-RP2\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := v.ReadInfo()
	if err != nil || !strings.Contains(string(b), "RPI-RP2") {
		t.Fatalf("case-insensitive INFO_UF2.TXT: %q %v", b, err)
	}
	if ok, _ := v.InfoPresent(); !ok {
		t.Fatal("not present")
	}
	f, err := v.Create("FIRMWARE.UF2")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("abc"))
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if got, _ := os.ReadFile(filepath.Join(dir, "FIRMWARE.UF2")); string(got) != "abc" {
		t.Fatal("copy content")
	}
	if _, err := v.Create("../escape.uf2"); err == nil {
		t.Fatal("path escape accepted")
	}
	gone := fw.DirVolume{Root: filepath.Join(dir, "detached")}
	_, err = gone.ReadInfo()
	if err == nil || strings.Contains(err.Error(), dir) {
		t.Fatalf("error must not contain the path: %v", err)
	}
	if ok, _ := gone.InfoPresent(); ok {
		t.Fatal("detached volume reported present")
	}
}
