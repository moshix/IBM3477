package emu

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"ibm3486/internal/board"
)

// The terminal's non-volatile setup memory (battery-backed RAM on the
// real board) is kept in ~/.config/ibm<model>/nvram.bin, or under
// $XDG_CONFIG_HOME when that is set. The file is created with the
// built-in default configuration the first time a terminal starts, is
// loaded at every power-on, and is rewritten whenever the firmware
// changes the memory (e.g. after the user saves in Setup).

// NVRAMPath returns the nvram.bin path for a model.
func NVRAMPath(model string) (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "ibm"+model, "nvram.bin"), nil
}

// nvMu serialises every read and write of the nvram.bin files: all
// terminals of a model in this process share one file (on the public
// server one visitor's Setup is everyone's), so concurrent power-ons and
// saves must neither see a half-written file nor trip over each other's
// temporary files.
var nvMu sync.Mutex

// Power-on counter: POST adds 1 to a 32-bit word in the non-volatile
// range at every power-on (3477 0xA90, F000:01D1-01EB; 3486 0x2F4,
// F000:0587-05A1), and the 3486 keeps its POST state (0x500-0x55F) in the
// range too. Nothing in the firmware reads the counter back for display
// or decisions that we know of. A change of these bytes alone
// (board.Model.NVVolatile) is therefore not saved: otherwise every
// power-on of every terminal would rewrite the shared file. They are
// saved along with any real change.

// loadNVRAM loads the saved setup memory into the board, or creates the
// file from the built-in default (already in the board) when there is
// none yet. A file of the wrong size (damaged, or from another build) is
// replaced by the default; the old file is kept as nvram.bin.bad. It
// returns the path to keep saving to ("" = not persisted).
func (m *Machine) loadNVRAM(model string) string {
	if m.b.NVRAMRange().End == 0 {
		return "" // model without non-volatile memory
	}
	path, err := NVRAMPath(model)
	if err != nil {
		log.Printf("nvram: %v (setup will not be saved)", err)
		return ""
	}
	nvMu.Lock()
	defer nvMu.Unlock()
	data, err := os.ReadFile(path)
	if err == nil {
		if lerr := m.b.LoadNVRAM(data); lerr != nil {
			// keep the old file (an older build's or a damaged one) as
			// nvram.bin.bad instead of losing that setup for good
			bad := path + ".bad"
			if rerr := os.Rename(path, bad); rerr != nil {
				log.Printf("nvram: %s: %v; cannot keep it as %s: %v (setup will not be saved)",
					path, lerr, bad, rerr)
				m.lastNV = m.b.SaveNVRAM()
				return "" // never overwrite a file we could not set aside
			}
			log.Printf("nvram: %s: %v (kept as %s, using the default setup)", path, lerr, bad)
			err = os.ErrNotExist // write the default
		}
	}
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		if err := writeNVRAM(path, m.b.SaveNVRAM()); err != nil {
			log.Printf("nvram: %v (setup will not be saved)", err)
			return ""
		}
	default:
		// unreadable (permissions, a directory, ...): use the default but
		// never overwrite what is there
		log.Printf("nvram: %v (using the default setup; it will not be saved)", err)
		m.lastNV = m.b.SaveNVRAM()
		return ""
	}
	m.lastNV = m.b.SaveNVRAM()
	return path
}

// saveNVRAM writes the setup memory if the firmware changed it since the
// last save (the power-on counter alone does not count), and the
// monitor's EEPROM if it changed (saveEEPROM). Called from the machine
// goroutine.
func (m *Machine) saveNVRAM() {
	m.saveEEPROM()
	if m.nvPath == "" {
		return
	}
	cur := m.b.SaveNVRAM()
	if !nvChanged(m.b.NVRAMRange().Start, m.b.NVRAMVolatile(), m.lastNV, cur) {
		return
	}
	nvMu.Lock()
	err := writeNVRAM(m.nvPath, cur)
	nvMu.Unlock()
	if err != nil {
		log.Printf("nvram: %v", err)
		return
	}
	m.lastNV = cur
}

// nvChanged reports whether two images of the range starting at base
// differ outside the volatile ranges (power-on counter, POST state).
func nvChanged(base uint32, volatile []board.Range, old, cur []byte) bool {
	if len(old) != len(cur) {
		return true
	}
outer:
	for i := range cur {
		if cur[i] == old[i] {
			continue
		}
		a := base + uint32(i)
		for _, r := range volatile {
			if a >= r.Start && a < r.End {
				continue outer
			}
		}
		return true
	}
	return false
}

// writeNVRAM replaces the file atomically: the data goes to a temporary
// file of its own in the same directory, is synced to disk, and is then
// renamed over the old file, so a reader or a crash never sees a
// half-written configuration. Callers hold nvMu.
func writeNVRAM(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, "nvram-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			os.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// The colour monitor (3487 HC) keeps its adjustments in its own EEPROM
// (board.Model.DefaultEEPROM), which the emulator keeps beside
// nvram.bin as board.Model.EEPROMFile (monitor-3487hc.bin). It is loaded
// at power-on and saved like nvram.bin: when it changed, about once a
// second and at Stop, atomically, under nvMu. A file of the wrong size,
// or one the firmware would not accept (board.Model.EEPROMValid, e.g. a
// wrong byte in its fixed set or no front-of-screen alignment), is kept
// as .bad and replaced by the factory image.

// EEPROMPath returns the monitor EEPROM file of a model and monitor
// ("" when that monitor has none).
func EEPROMPath(model string, m *board.Model) (string, error) {
	if m.EEPROMFile == "" {
		return "", nil
	}
	nv, err := NVRAMPath(model)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(nv), m.EEPROMFile), nil
}

// loadEEPROM loads the saved monitor EEPROM into the board (which starts
// with the factory image), or creates the file from that image. It
// returns the path to keep saving to ("" = not persisted).
func (m *Machine) loadEEPROM(model string) string {
	path, err := EEPROMPath(model, m.b.Model)
	if path == "" {
		if err != nil {
			log.Printf("monitor eeprom: %v (adjustments will not be saved)", err)
		}
		return ""
	}
	nvMu.Lock()
	defer nvMu.Unlock()
	data, err := os.ReadFile(path)
	if err == nil {
		valid := m.b.Model.EEPROMValid
		if len(data) != board.EEPROMSize || (valid != nil && !valid(data)) {
			bad := path + ".bad"
			if rerr := os.Rename(path, bad); rerr != nil {
				log.Printf("monitor eeprom: %s is not valid; cannot keep it as %s: %v (adjustments will not be saved)",
					path, bad, rerr)
				m.lastEE = m.b.I2C.SaveEEPROM()
				return ""
			}
			log.Printf("monitor eeprom: %s is not valid (%d bytes; kept as %s, using the factory image)",
				path, len(data), bad)
			err = os.ErrNotExist // write the factory image
		} else {
			m.b.I2C.LoadEEPROM(data)
		}
	}
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		if err := writeNVRAM(path, m.b.I2C.SaveEEPROM()); err != nil {
			log.Printf("monitor eeprom: %v (adjustments will not be saved)", err)
			return ""
		}
	default:
		// unreadable: use the factory image, never overwrite the file
		log.Printf("monitor eeprom: %v (using the factory image; adjustments will not be saved)", err)
		m.lastEE = m.b.I2C.SaveEEPROM()
		return ""
	}
	m.lastEE = m.b.I2C.SaveEEPROM()
	return path
}

// saveEEPROM writes the monitor EEPROM if the firmware changed it since
// the last save. Called from the machine goroutine.
func (m *Machine) saveEEPROM() {
	if m.eePath == "" {
		return
	}
	cur := m.b.I2C.SaveEEPROM()
	if bytes.Equal(cur, m.lastEE) {
		return
	}
	nvMu.Lock()
	err := writeNVRAM(m.eePath, cur)
	nvMu.Unlock()
	if err != nil {
		log.Printf("monitor eeprom: %v", err)
		return
	}
	m.lastEE = cur
}
