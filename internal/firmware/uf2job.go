package firmware

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// UF2 bootloader volumes.
//
// Sources: microsoft/uf2 README.md (commit
// 70fdee51cf15a487526e88ada2d52346596f80af) lines 186-211 (INFO_UF2.TXT, in
// any case, identifies a UF2 bootloader; its "Board-ID:" line is
// machine-readable) and lines 127-131 (a bootloader may reset once all blocks
// arrive); adafruit/Adafruit_nRF52_Bootloader 0.11.0 (commit
// c67f0bcf0fa8e841426335b1bbde91cda6ca1f50) src/usb/uf2/ghostfat.c lines
// 127-131 ("UF2 Bootloader <version>", "Model: <product>", "Board-ID:
// <board>", "Date: ..."); raspberrypi/pico-bootrom-rp2040 tag b2 (commit
// ef22cd8ede5bc007f81d7f2416b48db90f313434) bootrom/info_uf2.txt lines 1-3
// ("UF2 Bootloader v3.0", "Model: Raspberry Pi RP2", "Board-ID: RPI-RP2").

const (
	maxInfoUF2Bytes = 4 << 10
	uf2CopyChunk    = 64 * uf2BlockSize
	uf2TargetName   = "FIRMWARE.UF2"
	volumePoll      = 250 * time.Millisecond
)

// Volume is a mounted UF2 bootloader volume, exclusively used by one job.
type Volume interface {
	// ReadInfo returns the contents of INFO_UF2.TXT (at most 4 KiB).
	ReadInfo() ([]byte, error)
	// Create creates or truncates a file in the volume root.
	Create(name string) (VolumeFile, error)
	// InfoPresent reports whether INFO_UF2.TXT is still visible; false once the
	// volume has detached.
	InfoPresent() (bool, error)
}

// VolumeFile is a file being written to a Volume.
type VolumeFile interface {
	io.Writer
	Sync() error
	Close() error
}

// InfoUF2 is the parsed INFO_UF2.TXT.
type InfoUF2 struct {
	Bootloader string `json:"bootloader"`
	Model      string `json:"model,omitempty"`
	BoardID    string `json:"boardId"`
}

func parseInfoUF2(b []byte) (InfoUF2, error) {
	var info InfoUF2
	if len(b) > maxInfoUF2Bytes {
		return info, errors.New("INFO_UF2.TXT is larger than 4 KiB")
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			if !strings.HasPrefix(line, "UF2 Bootloader") {
				return info, errors.New("INFO_UF2.TXT does not start with \"UF2 Bootloader\"")
			}
			info.Bootloader = line
			first = false
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "Model":
			info.Model = strings.TrimSpace(v)
		case "Board-ID":
			info.BoardID = strings.TrimSpace(v)
		}
	}
	if first {
		return info, errors.New("INFO_UF2.TXT is empty")
	}
	if info.BoardID == "" {
		return info, errors.New("INFO_UF2.TXT has no Board-ID line")
	}
	return info, nil
}

func (j *job) runUF2() result {
	v := j.ep.Volume
	exp := j.plan.Expect.UF2
	w := j.plan.Writes[0]
	nothing := "Nothing was copied to the bootloader volume; the device is unchanged and still in its UF2 bootloader. Reset it to return to the previous firmware."
	stop := func(err error) result {
		state, code, detail := classify(err)
		return result{state: state, code: code, detail: detail, device: nothing}
	}
	j.phase(PhaseCheckingVolume, "reading INFO_UF2.TXT")
	if j.cancelled() {
		return stop(errCancelled)
	}
	raw, err := v.ReadInfo()
	if err != nil {
		return stop(refuse(CodeVolumeUnreadable, "INFO_UF2.TXT could not be read (%v); select the bootloader volume", err))
	}
	info, err := parseInfoUF2(raw)
	if err != nil {
		return stop(refuse(CodeVolumeNotBootloader, "%v", err))
	}
	if info.BoardID != exp.BoardID {
		return stop(refuse(CodeUF2Board, "the bootloader reports Board-ID %q, the manifest targets %q", info.BoardID, exp.BoardID))
	}
	if j.cancelled() {
		return stop(errCancelled)
	}
	data := j.art.role(w.Role)
	f, err := v.Create(uf2TargetName)
	if err != nil {
		return stop(&volumeError{fmt.Errorf("the volume refused the new file: %w", err)})
	}
	j.update(func(s *Status) { s.Phase, s.CurrentFile, s.Message = PhaseCopying, w.Name, "copying the UF2 image" })
	var copied int64
	partial := func(err error) result {
		_ = f.Close()
		state, code, detail := classify(err)
		blocks := copied / uf2BlockSize
		return result{state: state, code: code, detail: detail,
			device:   fmt.Sprintf("The copy stopped after %d of %d UF2 blocks. A UF2 bootloader writes blocks as they arrive, so the application region is probably partly overwritten and the device will stay in (or return to) its bootloader. Copy the complete UF2 again, or recover with the upstream tools.", blocks, len(data)/uf2BlockSize),
			recovery: j.uf2Recovery()}
	}
	for copied < int64(len(data)) {
		if j.cancelled() {
			return partial(errCancelled)
		}
		end := copied + uf2CopyChunk
		if end > int64(len(data)) {
			end = int64(len(data))
		}
		n, err := f.Write(data[copied:end])
		copied += int64(n)
		j.update(func(s *Status) {
			s.BytesWritten = copied
			s.Message = fmt.Sprintf("copied %d of %d bytes", copied, len(data))
		})
		if err != nil {
			return partial(&volumeError{fmt.Errorf("writing to the volume: %w", err)})
		}
		if n == 0 {
			return partial(&volumeError{errors.New("writing to the volume made no progress")})
		}
	}
	var closeNote string
	if err := f.Sync(); err != nil {
		closeNote = "Flushing reported an error (" + err.Error() + "), which is common when the bootloader restarts as soon as the last block arrives. "
	}
	if err := f.Close(); err != nil && closeNote == "" {
		closeNote = "Closing the file reported an error (" + err.Error() + "), which is common when the bootloader restarts as soon as the last block arrives. "
	}
	j.phase(PhaseObserving, "waiting for the bootloader volume to detach")
	detached, waited := j.observeDetach(v)
	verified := []string{fmt.Sprintf("bootloader Board-ID %q matched", info.BoardID), fmt.Sprintf("%s copied in full (%d bytes)", w.Name, copied)}
	var device string
	if detached {
		device = fmt.Sprintf("%sThe bootloader volume detached %s after the copy, which is consistent with the bootloader accepting the image and restarting. MeshBridge cannot read the device's flash through a UF2 volume: reconnect the radio and confirm it reports firmware %s.", closeNote, waited.Round(100*time.Millisecond), j.plan.Version)
		verified = append(verified, "the volume detached after the copy")
	} else {
		device = fmt.Sprintf("%sThe bootloader volume is still present %s after the copy. The bootloader may have rejected blocks or still be waiting; check the device, and if it stays in the bootloader copy the file again or use the upstream tools.", closeNote, waited.Round(100*time.Millisecond))
	}
	return result{state: StateCopied, detail: "UF2 copied; acceptance by the bootloader is not observable", device: device, verified: verified, recovery: j.uf2Recovery()}
}

func (j *job) observeDetach(v Volume) (bool, time.Duration) {
	start := time.Now()
	deadline := start.Add(j.m.opts.Timeouts.VolumeObserve)
	for time.Now().Before(deadline) {
		present, err := v.InfoPresent()
		if err == nil && !present {
			return true, time.Since(start)
		}
		sleepFor(volumePoll)
	}
	return false, time.Since(start)
}

func (j *job) uf2Recovery() []string {
	steps := []string{
		"Enter the UF2 bootloader again (on most nRF52840 boards double-press RESET; on RP2040 boards hold BOOTSEL while connecting USB) and copy the complete UF2 file to the volume.",
	}
	switch j.plan.Project {
	case ProjectMeshtastic:
		steps = append(steps, fmt.Sprintf("Or use the Meshtastic Web Flasher or the release %s archive's UF2 for this board.", j.plan.Version))
	case ProjectMeshCore:
		steps = append(steps, fmt.Sprintf("Or use the MeshCore web flasher or the release %s UF2 for this board.", j.plan.Version))
	}
	return steps
}

// DirVolume is a Volume backed by a mounted directory (a drive root such as
// "E:\" on Windows or a mount point on Linux). Errors never include the path.
type DirVolume struct{ Root string }

func stripPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s: %w", pe.Op, pe.Err)
	}
	return err
}

func (d DirVolume) infoName() (string, error) {
	entries, err := os.ReadDir(d.Root)
	if err != nil {
		return "", stripPath(err)
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), "INFO_UF2.TXT") && e.Type().IsRegular() {
			return e.Name(), nil
		}
	}
	return "", fs.ErrNotExist
}

// ReadInfo implements Volume.
func (d DirVolume) ReadInfo() ([]byte, error) {
	name, err := d.infoName()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(d.Root, name))
	if err != nil {
		return nil, stripPath(err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxInfoUF2Bytes+1))
	if err != nil {
		return nil, stripPath(err)
	}
	return b, nil
}

// Create implements Volume.
func (d DirVolume) Create(name string) (VolumeFile, error) {
	if name != filepath.Base(name) || name == "." || name == ".." {
		return nil, errors.New("invalid file name")
	}
	f, err := os.OpenFile(filepath.Join(d.Root, name), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, stripPath(err)
	}
	return pathlessFile{f}, nil
}

// InfoPresent implements Volume.
func (d DirVolume) InfoPresent() (bool, error) {
	// A missing INFO_UF2.TXT and an unreadable root (how a detached drive
	// usually surfaces) both mean the bootloader volume is gone.
	_, err := d.infoName()
	return err == nil, nil
}

type pathlessFile struct{ f *os.File }

func (p pathlessFile) Write(b []byte) (int, error) {
	n, err := p.f.Write(b)
	return n, stripPath(err)
}
func (p pathlessFile) Sync() error  { return stripPath(p.f.Sync()) }
func (p pathlessFile) Close() error { return stripPath(p.f.Close()) }
