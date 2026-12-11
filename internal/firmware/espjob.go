package firmware

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// runESP drives the ROM loader: reset into download mode, sync, identify the
// chip and its security state, attach and size the flash, re-check the
// device's partition table and boot slot (update), write each region with
// FLASH_BEGIN/FLASH_DATA (each block sent once; a failed write is never
// retried), verify each region with SPI_FLASH_MD5 and hard-reset.
func (j *job) runESP() result {
	p := j.ep.Port
	t := j.m.opts.Timeouts
	c := newROMClient(p, t.Command)
	ln := &lines{p: p}
	style := resetStyle(j.plan.ResetSequence)
	for _, w := range j.plan.Writes {
		j.regions = append(j.regions, &region{w: w})
	}

	if j.cancelled() {
		return j.espStopped(errCancelled, false, ln, style)
	}
	stub, err := j.connect(c, ln, style)
	if err != nil {
		return j.espStopped(err, false, ln, style)
	}
	if stub {
		return j.espStopped(refuse(CodeChipUnsupported, "a flasher stub left by another tool answered instead of the ROM loader; power-cycle the device and retry"), true, ln, style)
	}

	j.phase(PhaseDetecting, "identifying the chip and its security state")
	chip, rep, err := detectChip(c)
	if err != nil {
		return j.espStopped(err, true, ln, style)
	}
	j.update(func(s *Status) { r := rep; s.Bootloader = &r })
	if err := checkSecurity(rep, j.plan.Chip); err != nil {
		return j.espStopped(err, true, ln, style)
	}
	if style == resetUSBJTAG && chip.family == ChipESP32S3 {
		if err := disableS3Watchdogs(c); err != nil {
			return j.espStopped(err, true, ln, style)
		}
	}
	if j.cancelled() {
		return j.espStopped(errCancelled, true, ln, style)
	}

	j.phase(PhaseAttaching, "attaching and sizing the SPI flash")
	size, vendor, err := attachFlash(c, chip)
	if err != nil {
		return j.espStopped(err, true, ln, style)
	}
	rep.FlashBytes, rep.FlashVendor = size, vendor
	j.update(func(s *Status) { r := rep; s.Bootloader = &r })
	if size < j.plan.Expect.MinFlashBytes {
		return j.espStopped(refuse(CodeFlashTooSmall, "the device has %s of flash, the target needs %s", fmtBytes(size), fmtBytes(j.plan.Expect.MinFlashBytes)), true, ln, style)
	}
	if j.cancelled() {
		return j.espStopped(errCancelled, true, ln, style)
	}

	if j.plan.Kind == KindUpdate {
		j.phase(PhaseValidating, "reading the device's partition table and OTA data")
		boot, err := j.checkDeviceLayout(c)
		if err != nil {
			return j.espStopped(err, true, ln, style)
		}
		rep.BootPartition = boot
		j.update(func(s *Status) { r := rep; s.Bootloader = &r })
	}
	if j.cancelled() {
		return j.espStopped(errCancelled, true, ln, style)
	}

	if j.plan.Baud != 115200 {
		if err := c.changeBaud(j.plan.Baud); err != nil {
			return j.espStopped(err, true, ln, style)
		}
		if err := p.SetBaud(j.plan.Baud); err != nil {
			return j.espStopped(&portError{err}, true, ln, style)
		}
		sleepFor(50 * time.Millisecond)
		if err := p.Flush(); err != nil {
			return j.espStopped(&portError{err}, true, ln, style)
		}
		c.resetDecoder()
	}

	for i, r := range j.regions {
		if i > 0 && j.cancelled() {
			break
		}
		if err := j.writeRegion(c, chip, r); err != nil {
			return j.espStopped(err, true, ln, style)
		}
	}

	for _, r := range j.regions {
		if !r.written {
			continue
		}
		j.update(func(s *Status) {
			s.Phase, s.CurrentFile = PhaseVerifying, r.w.Name
			s.Message = "verifying " + r.w.Name + " with the ROM's MD5 read-back"
		})
		got, err := c.flashMD5(r.w.Offset, r.w.Size, perMB(t.Command, t.MD5PerMB, r.w.Size))
		if err != nil {
			return j.espStopped(err, true, ln, style)
		}
		if got != r.w.MD5 {
			return j.espStopped(&verifyError{name: r.w.Name, got: got, want: r.w.MD5}, true, ln, style)
		}
		r.verified = true
	}

	j.phase(PhaseResetting, "restarting the device")
	resetNote := j.resetAfter(c, ln, style, chip)
	verified := j.verifiedList()
	if j.cancelled() && !j.allWritten() {
		return result{
			state: StateCancelled, code: CodeCancelled, detail: "cancelled by the operator after completing the region in progress",
			device:   fmt.Sprintf("Cancelled before every region was written. Written and verified: %s. Not written: %s. %s The device may now hold a mix of old and new firmware regions; run a full install or the upstream recovery steps if it does not start.", joinOr(verified, "none"), joinOr(j.notStarted(), "none"), resetNote),
			recovery: j.espRecovery(), verified: verified,
		}
	}
	return result{
		state:    StateSucceeded,
		detail:   fmt.Sprintf("%d region(s) written and verified", len(verified)),
		device:   fmt.Sprintf("Written and verified by MD5 read-back: %s. %s MeshBridge has not observed the new firmware start: reconnect the radio and confirm it reports firmware %s.", strings.Join(verified, "; "), resetNote, j.plan.Version),
		verified: verified,
	}
}

// connect resets the chip into download mode (unless manual) and syncs.
func (j *job) connect(c *romClient, ln *lines, style resetStyle) (bool, error) {
	t := j.m.opts.Timeouts
	p := j.ep.Port
	syncOnce := func() (bool, error) {
		stub, err := c.sync(t.Sync)
		if err != nil && !errors.Is(err, errLinkLost) {
			sleepFor(syncRetryGap)
		}
		return stub, err
	}
	if style == resetNone {
		j.phase(PhaseSyncing, "waiting for a device held in ROM download mode (manual reset)")
		if err := p.Flush(); err != nil {
			return false, &portError{err}
		}
		c.resetDecoder()
		deadline := time.Now().Add(t.ManualSync)
		for time.Now().Before(deadline) {
			if j.cancelled() {
				return false, errCancelled
			}
			stub, err := syncOnce()
			if err == nil || errors.Is(err, errLinkLost) {
				return stub, err
			}
		}
		return false, errNoSync
	}
	for attempt := 0; attempt < t.ConnectAttempts; attempt++ {
		if j.cancelled() {
			return false, errCancelled
		}
		j.phase(PhaseEnterBootload, fmt.Sprintf("resetting into ROM download mode (%s, attempt %d of %d)", style, attempt+1, t.ConnectAttempts))
		if err := p.Flush(); err != nil {
			return false, &portError{err}
		}
		var err error
		j.linesTouched = true
		if style == resetUSBJTAG {
			err = usbJTAGReset(ln)
		} else {
			delay := resetDelayShort
			if attempt%2 == 1 {
				delay = resetDelayLong
			}
			err = classicReset(ln, delay)
		}
		if err != nil {
			return false, &portError{err}
		}
		j.phase(PhaseSyncing, "synchronising with the ROM loader")
		if err := p.Flush(); err != nil {
			return false, &portError{err}
		}
		c.resetDecoder()
		for k := 0; k < syncTriesPerAttempt; k++ {
			stub, err := syncOnce()
			if err == nil || errors.Is(err, errLinkLost) {
				return stub, err
			}
		}
	}
	return false, errNoSync
}

func checkSecurity(rep BootloaderReport, want string) error {
	if rep.Chip != want {
		return refuse(CodeChipMismatch, "the ROM reports an %s, the manifest targets %s", rep.Chip, want)
	}
	if rep.SecureDownload {
		return refuse(CodeSecureDownload, "the chip is in secure download mode; MeshBridge cannot read back or verify flash and will not write")
	}
	if rep.SecureBoot {
		return refuse(CodeSecureBoot, "secure boot is enabled; unsigned images would not boot and MeshBridge does not sign images")
	}
	if rep.FlashEncryption {
		return refuse(CodeFlashEncryption, "flash encryption is enabled; plaintext writes would corrupt the firmware")
	}
	return nil
}

// attachFlash attaches the SPI flash, reads its JEDEC ID and tells the ROM its
// size. It returns the size and the JEDEC manufacturer byte.
func attachFlash(c *romClient, chip espChip) (int64, string, error) {
	v, err := spiAttachValue(c, chip)
	if err != nil {
		return 0, "", err
	}
	if err := c.spiAttach(v); err != nil {
		return 0, "", err
	}
	id, err := readFlashID(c, chip)
	if err != nil {
		return 0, "", err
	}
	size := flashSizeFromID(id)
	vendor := fmt.Sprintf("%02x", id&0xFF)
	if size == 0 {
		return 0, vendor, refuse(CodeFlashUnknown, "the SPI flash did not report a recognised size (JEDEC ID %06x)", id)
	}
	if size > romMaxFlashBytes {
		return size, vendor, refuse(CodeFlashTooLarge, "the device has %s of flash; above 16 MiB the ROM loader lacks 32-bit addressing", fmtBytes(size))
	}
	if err := c.spiSetParams(uint32(size)); err != nil {
		return size, vendor, err
	}
	return size, vendor, nil
}

// checkDeviceLayout reads the partition table and OTA data from the device,
// requires the table to equal the manifest's and the active boot partition to
// be the one the update writes. It returns the boot partition's name.
func (j *job) checkDeviceLayout(c *romClient) (string, error) {
	raw, err := c.readFlashSlow(PartitionTableOffset, partitionTableMaxLen)
	if err != nil {
		return "", err
	}
	table, err := parsePartitionTable(raw)
	if err != nil {
		return "", refuse(CodePartitionTable, "the device's partition table could not be parsed (%v); an update cannot be confirmed safe, use a full install", err)
	}
	if !samePartitions(table, j.plan.Expect.Partitions) {
		return "", refuse(CodePartitionTable, "the device's partition table differs from the manifest's; an update would write the wrong region, use a full install")
	}
	var e0, e1 []byte
	for _, q := range table {
		if q.Type == "data" && q.SubType == "ota" {
			if e0, err = c.readFlashSlow(q.Offset, 32); err != nil {
				return "", err
			}
			if e1, err = c.readFlashSlow(q.Offset+espSectorSize, 32); err != nil {
				return "", err
			}
			break
		}
	}
	boot, err := bootPartition(table, e0, e1)
	if err != nil {
		return "", refuse(CodeBootSlot, "the device's boot partition cannot be determined (%v)", err)
	}
	if boot.Name != j.plan.Expect.AppPartition {
		return boot.Name, refuse(CodeBootSlot, "the device boots from partition %q but the update writes %q, so the new firmware would not run; use a full install", boot.Name, j.plan.Expect.AppPartition)
	}
	return boot.Name, nil
}

func (j *job) writeRegion(c *romClient, chip espChip, r *region) error {
	t := j.m.opts.Timeouts
	data := j.art.role(r.w.Role)
	j.update(func(s *Status) {
		s.Phase, s.CurrentFile = PhaseWriting, r.w.Name
		s.Message = fmt.Sprintf("erasing %s at %#x", fmtBytes(r.w.Size), r.w.Offset)
		if s.CancelRequested {
			s.Message = "cancel requested: completing " + r.w.Name + " first"
		}
	})
	r.begun = true
	blocks, err := c.flashBegin(chip.family, r.w.Offset, r.w.Size, perMB(t.Command, t.ErasePerMB, r.w.Size))
	if err != nil {
		return err
	}
	block := make([]byte, romBlockSize)
	for seq := 0; seq < blocks; seq++ {
		start := seq * romBlockSize
		end := start + romBlockSize
		if end > len(data) {
			end = len(data)
		}
		n := copy(block, data[start:end])
		for k := n; k < romBlockSize; k++ {
			block[k] = 0xFF
		}
		if err := c.flashData(block, seq); err != nil {
			return err
		}
		r.acked += int64(n)
		j.update(func(s *Status) {
			s.BytesWritten += int64(n)
			if !s.CancelRequested {
				s.Message = fmt.Sprintf("writing %s: %d of %d bytes", r.w.Name, r.acked, r.w.Size)
			}
		})
	}
	r.written = true
	return nil
}

// resetAfter clears the S3 force-download flag and pulses EN, or asks the
// operator to press RESET in manual mode. It returns a sentence for the
// device-state description.
func (j *job) resetAfter(c *romClient, ln *lines, style resetStyle, chip espChip) string {
	if chip.family == ChipESP32S3 {
		_ = c.writeReg(s3RTCOption1, 0, s3ForceDownloadMask) // esptool ignores failures here too
	}
	if style == resetNone {
		return "Press the device's RESET button to start it (manual reset mode)."
	}
	if err := hardReset(ln); err != nil {
		return "MeshBridge could not pulse the reset line (" + err.Error() + "); press the device's RESET button."
	}
	return "A hard reset was issued through RTS."
}

func (j *job) verifiedList() []string {
	var out []string
	for _, r := range j.regions {
		if r.verified {
			out = append(out, describeWrite(r.w))
		}
	}
	return out
}

func (j *job) notStarted() []string {
	var out []string
	for _, r := range j.regions {
		if !r.begun {
			out = append(out, describeWrite(r.w))
		}
	}
	return out
}

func (j *job) allWritten() bool {
	for _, r := range j.regions {
		if !r.written {
			return false
		}
	}
	return true
}

// espStopped builds the terminal result for a job that did not succeed.
// inROM reports whether the ROM loader answered SYNC.
func (j *job) espStopped(err error, inROM bool, ln *lines, style resetStyle) result {
	state, code, detail := classify(err)
	var partial *region
	var written, unverified []string
	anyBegun := false
	for _, r := range j.regions {
		if r.begun {
			anyBegun = true
		}
		switch {
		case r.begun && !r.written:
			partial = r
		case r.written && !r.verified:
			unverified = append(unverified, describeWrite(r.w))
			written = append(written, describeWrite(r.w))
		case r.verified:
			written = append(written, describeWrite(r.w))
		}
	}
	res := result{state: state, code: code, detail: detail, recovery: j.espRecovery(), verified: j.verifiedList()}
	if !anyBegun {
		switch {
		case !inROM && !j.linesTouched:
			res.device = "Nothing was written and the device was not reset; it is still in the state it was in before the job (its previous firmware, or download mode if it was put there by hand)."
		case !inROM && style != resetNone:
			if rerr := hardReset(ln); rerr != nil {
				res.device = "Nothing was written. The device did not answer the ROM loader, and pulsing its reset line failed (" + rerr.Error() + "); press its RESET button or reconnect USB."
			} else {
				res.device = "Nothing was written. The device did not answer the ROM loader; MeshBridge pulsed its reset line so it should restart into its previous firmware. If it does not, press its RESET button or reconnect USB."
			}
		case !inROM:
			res.device = "Nothing was written. The device did not answer the ROM loader: check that it is held in download mode (hold BOOT, press and release RESET, release BOOT) and retry, or press RESET to return to its previous firmware."
		case style == resetNone:
			res.device = "Nothing was erased or written. The device is still in ROM download mode; press its RESET button to return to the previous firmware."
		default:
			if rerr := hardReset(ln); rerr != nil {
				res.device = "Nothing was erased or written. The device is still in ROM download mode and MeshBridge could not reset it (" + rerr.Error() + "); press its RESET button."
			} else {
				res.device = "Nothing was erased or written. MeshBridge reset the device, so it should be running its previous firmware."
			}
		}
		if state == StateRefused || state == StateCancelled {
			res.recovery = nil
		}
		return res
	}
	var b strings.Builder
	var ve *verifyError
	switch {
	case partial != nil:
		fmt.Fprintf(&b, "%s was being erased and written when the job stopped (%d of %d bytes acknowledged): treat that region as erased or incomplete; the firmware in it will not start. ", describeWrite(partial.w), partial.acked, partial.w.Size)
		b.WriteString("The second-stage bootloader may fall back to another application partition that holds a valid image; otherwise the device will restart repeatedly. ")
	case errors.As(err, &ve):
		fmt.Fprintf(&b, "Read-back verification failed (%s): the flash differs from the artifact and the device will probably not start that firmware. ", ve.Error())
	default:
		b.WriteString("Every planned block was acknowledged by the ROM loader, but MD5 read-back verification did not complete; the flash contents are unverified. ")
	}
	fmt.Fprintf(&b, "Fully written regions: %s. Unverified: %s. Not started: %s. ", joinOr(written, "none"), joinOr(unverified, "none"), joinOr(j.notStarted(), "none"))
	b.WriteString("MeshBridge did not reset the device after this failure; if it is still powered it remains in ROM download mode. The ROM loader is in mask ROM and is not affected, so the device can be recovered over USB with the steps below.")
	res.device = b.String()
	return res
}

func (j *job) espRecovery() []string {
	steps := []string{
		"Enter the ROM download mode by hand: hold BOOT (GPIO0), press and release RESET (EN), then release BOOT.",
		"Retry the MeshBridge job with reset mode \"manual\" (an update rewrites only the application partition; a full install rewrites the factory image).",
	}
	switch j.plan.Project {
	case ProjectMeshtastic:
		steps = append(steps, fmt.Sprintf("Or use the Meshtastic tools for release %s: the Meshtastic Web Flasher, or device-update.sh/device-update.bat (application at 0x10000) or device-install.sh/device-install.bat (erase and full install) from the release archive; both call esptool.", j.plan.Version))
	case ProjectMeshCore:
		steps = append(steps, fmt.Sprintf("Or use the MeshCore web flasher, or esptool with the release's -merged.bin written at offset 0x0 (full install) or the plain .bin at 0x10000 (update) for %s.", j.plan.Version))
	}
	steps = append(steps, fmt.Sprintf("With esptool directly: esptool --chip %s --port <port> --before no-reset write-flash <offset> <file>, using the offsets listed in the plan.", j.plan.Chip))
	return steps
}
