package emu

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"ibm3486/internal/board"
)

// i2cWrite writes one byte to the monitor EEPROM the way the firmware
// does, by bit-banging the I2C lines in 0x2012F (bit 0 = 1 pulls SDA
// low, bit 1 = 1 pulls SCL low; bits 3-4 are written as 1, i2c.go).
func i2cWrite(b *board.Board, addr, v uint8) {
	set := func(sdaLow, sclLow bool) {
		x := uint8(0x18)
		if sdaLow {
			x |= 1
		}
		if sclLow {
			x |= 2
		}
		b.Video.Write(0x2F, x)
	}
	set(false, false)
	set(true, false) // START: SDA falls while SCL is high
	set(true, true)
	for _, by := range []uint8{0xA0, addr, v} {
		for i := 7; i >= 0; i-- {
			low := by&(1<<i) == 0
			set(low, true)
			set(low, false)
			set(low, true)
		}
		set(false, true) // release SDA for the slave's ACK
		set(false, false)
		set(false, true)
	}
	set(true, true)
	set(true, false)
	set(false, false) // STOP: SDA rises while SCL is high
}

// TestMonitorEEPROMFile: the colour monitor's EEPROM is kept in
// $XDG_CONFIG_HOME/ibm3486/monitor-3487hc.bin: created from the factory
// image, loaded at power-on, saved when the firmware changes it; a file
// the firmware would not accept is set aside as .bad and replaced. The
// monochrome monitors have no such file.
func TestMonitorEEPROMFile(t *testing.T) {
	need3486(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := EEPROMPath("3486", &board.Model3486)
	if err != nil || filepath.Base(path) != "monitor-3487hc.bin" ||
		filepath.Base(filepath.Dir(path)) != "ibm3486" {
		t.Fatalf("path %q %v", path, err)
	}
	if p, _ := EEPROMPath("3486", &board.Model3486Mono); p != "" {
		t.Fatalf("mono monitor has an EEPROM file %q", p)
	}
	m, err := New("3486", os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	factory, err := os.ReadFile(path)
	if err != nil || len(factory) != board.EEPROMSize || !board.ValidEEPROM3487HC(factory) ||
		!bytes.Equal(factory[:len(board.Default3487HCEEPROM)], board.Default3487HCEEPROM) {
		t.Fatalf("factory file: %v (%d bytes)", err, len(factory))
	}

	// a firmware write is saved (the machine saves about once a second
	// and at Stop through saveNVRAM)
	i2cWrite(m.b, 0x29, 0x5A)
	m.saveNVRAM()
	saved, _ := os.ReadFile(path)
	if len(saved) != board.EEPROMSize || saved[0x29] != 0x5A {
		t.Fatalf("EEPROM write not saved: byte 29 = %02X", saved[0x29])
	}

	// the next power-on loads it
	m2, err := New("3486", os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	if got := m2.b.I2C.SaveEEPROM(); !bytes.Equal(got, saved) {
		t.Fatal("saved EEPROM not loaded")
	}

	// invalid files: wrong size, and no front-of-screen alignment
	for _, bad := range [][]byte{saved[:100], func() []byte {
		p := append([]byte(nil), saved...)
		p[0x30] = 0x55
		return p
	}()} {
		os.Remove(path + ".bad")
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		m3, err := New("3486", os.DirFS("../.."))
		if err != nil {
			t.Fatal(err)
		}
		if got := m3.b.I2C.SaveEEPROM(); !bytes.Equal(got, factory) {
			t.Fatal("invalid EEPROM file was loaded")
		}
		if got, _ := os.ReadFile(path); !bytes.Equal(got, factory) {
			t.Fatal("invalid EEPROM file not replaced by the factory image")
		}
		if got, err := os.ReadFile(path + ".bad"); err != nil || !bytes.Equal(got, bad) {
			t.Fatalf("invalid EEPROM file not kept as .bad: %v", err)
		}
	}
}

// TestMonitorEEPROMPowerOn: a colour terminal powered on again from its
// saved files keeps a monitor adjustment and still passes POST test 1.
func TestMonitorEEPROMPowerOn(t *testing.T) {
	need3486(t)
	if testing.Short() {
		t.Skip("boots the firmware twice")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := boot3486Machine(t, "")
	i2cWrite(m.b, 0x29, 0x1E) // an adjustment byte (EEPROM 29/2A, F000:30CC)
	m.saveNVRAM()
	m2 := boot3486Machine(t, "")
	if got := m2.b.I2C.SaveEEPROM()[0x29]; got != 0x1E {
		t.Fatalf("adjustment not kept: %02X", got)
	}
	if led, e := m2.b.IO.LED(), m2.b.Mem()[0x51E]; led != 0 || e != 0 {
		t.Fatalf("POST after power-on: LED %02X, 51E %02X", led, e)
	}
}

// TestUnreadableSetupFiles: when nvram.bin or monitor-3487hc.bin cannot
// be read (here: directories in their place), the terminal starts with
// the defaults and never writes over them.
func TestUnreadableSetupFiles(t *testing.T) {
	need3486(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	nv, _ := NVRAMPath("3486")
	ee, _ := EEPROMPath("3486", &board.Model3486)
	for _, p := range []string{nv, ee} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New("3486", os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	if m.nvPath != "" || m.eePath != "" {
		t.Fatalf("unreadable files will be saved to: %q %q", m.nvPath, m.eePath)
	}
	if !bytes.Equal(m.b.SaveNVRAM(), board.Model3486.DefaultNVRAM) {
		t.Fatal("not the default setup")
	}
	m.saveNVRAM()
	for _, p := range []string{nv, ee} {
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			t.Fatalf("%s was replaced: %v", p, err)
		}
	}
}
