package emu

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ibm3486/internal/board"
	"ibm3486/internal/tn5250"
)

func need3486(t *testing.T) {
	t.Helper()
	if _, err := os.Stat("../../IBM3486.bin"); err != nil {
		t.Skip("3486 ROM not present")
	}
}

// host3486 is a minimal controller.Host with a fixed 24x80 screen.
type host3486 struct {
	scr   tn5250.ScreenState
	typed []rune
	keys  []string
}

func (h *host3486) Screen() tn5250.ScreenState { return h.scr }
func (h *host3486) TypeChar(r rune)            { h.typed = append(h.typed, r) }
func (h *host3486) Key(name string)            { h.keys = append(h.keys, name) }

// boot3486Machine builds a 3486 terminal with the given monitor and runs
// its firmware (not in real time) to the run time.
func boot3486Machine(t *testing.T, monitor string) *Machine {
	t.Helper()
	need3486(t)
	m, err := NewMonitor("3486", monitor, os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	m.b.Run(450_000_000)
	return m
}

// TestMachine3486Monitors: the monitor choices give the expected board,
// an unknown one is refused, and the 3477 has none.
func TestMachine3486Monitors(t *testing.T) {
	need3486(t)
	for mon, straps := range map[string]uint8{"": 0x4C, board.MonitorColor: 0x4C,
		board.MonitorMono: 0x4A, board.Monitor3486: 0x42} {
		m, err := NewMonitor("3486", mon, os.DirFS("../.."))
		if err != nil {
			t.Fatal(err)
		}
		if m.b.Model.Straps != straps {
			t.Fatalf("monitor %q: straps %02X, want %02X", mon, m.b.Model.Straps, straps)
		}
	}
	if _, err := NewMonitor("3486", "plasma", os.DirFS("../..")); err == nil {
		t.Fatal("unknown monitor accepted")
	}
	if _, err := NewMonitor("3477", board.MonitorMono, os.DirFS("../..")); err == nil {
		t.Fatal("3477 monitor choice accepted")
	}
}

// TestMachine3486NVRAMFile: a new 3486 terminal writes its default setup
// to ~/.config/ibm3486/nvram.bin (XDG_CONFIG_HOME in tests), which then
// boots straight to the run time.
func TestMachine3486NVRAMFile(t *testing.T) {
	need3486(t)
	path, err := NVRAMPath("3486")
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(path)
	m, err := New("3486", os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(filepath.Dir(path)) != "ibm3486" {
		t.Fatalf("nvram path %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, board.Model3486.DefaultNVRAM) {
		t.Fatal("nvram.bin is not the default setup")
	}
	m.b.Run(450_000_000)
	// only the power-on counter and POST state changed: nothing to save
	if nvChanged(m.b.NVRAMRange().Start, m.b.NVRAMVolatile(), m.lastNV, m.b.SaveNVRAM()) {
		t.Fatal("booting changed the setup memory beyond its volatile parts")
	}
}

// TestSnapshot3486Colour: on the colour monitor the published snapshot
// carries a colour per cell and the palette; a host screen arrives
// through the workstation controller, its text decoded, attribute bytes
// in the 3477 format (reverse 01 kept, colour only in Colors).
func TestSnapshot3486Colour(t *testing.T) {
	m := boot3486Machine(t, "")
	h := &host3486{scr: tn5250.ScreenState{Rows: 24, Cols: 80, Data: make([]byte, 24*80),
		Connected: true, ErrorRow: 23}}
	// row 1: red "RED", reverse turquoise "TQ", then green again
	copy(h.scr.Data[80:], []byte{0x28, 0xD9, 0xC5, 0xC4, 0x31, 0xE3, 0xD8, 0x20})
	m.attach(h)
	const ms = cpuHz / 1000
	for i := 0; i < 2000; i++ {
		m.run(ms)
	}
	if m.ctl == nil || !m.ctl.Online {
		t.Fatal("station not online")
	}
	s := newPublisher().check(m, time.Now())
	if s == nil || !s.Color || s.Palette == nil || len(s.Colors) != s.Rows*s.Cols {
		t.Fatalf("snapshot colour fields: %+v", s)
	}
	if *s.Palette != board.Palette || s.Palette == &board.Palette {
		t.Fatal("snapshot palette is not a copy of board.Palette")
	}
	if !strings.HasPrefix(s.Text[1], " RED TQ ") {
		t.Fatalf("row 1 text %q", s.Text[1])
	}
	at := func(c int) (attr, col uint8) { return s.Cells[(s.Cols+c)*3+1], s.Colors[s.Cols+c] }
	if a, c := at(1); c != board.ColorRed || a != 0x08 {
		t.Fatalf("RED: attribute %02X colour %d", a, c)
	}
	if a, c := at(5); c != board.ColorTurquoise || a != 0x11 {
		t.Fatalf("TQ: attribute %02X colour %d", a, c)
	}
	if s.CellWidth != 12 {
		t.Fatalf("cell width %d, want 12", s.CellWidth)
	}
	// keys reach the host through the terminal
	m.b.IO.Keyboard().Key(0x1C) // A
	for i := 0; i < 200; i++ {
		m.run(ms)
	}
	m.b.IO.Keyboard().Key(0xF0, 0x1C)
	for i := 0; i < 200; i++ {
		m.run(ms)
	}
	if string(h.typed) != "a" {
		t.Fatalf("host got %q", string(h.typed))
	}
}

// TestSnapshot3486Mono: the monochrome monitors publish no colours, and a
// non-display (password) field is marked as on the 3477 (third cell byte
// bit 7), so neither the page nor the copy text shows it.
func TestSnapshot3486Mono(t *testing.T) {
	m := boot3486Machine(t, board.MonitorMono)
	h := &host3486{scr: tn5250.ScreenState{Rows: 24, Cols: 80, Data: make([]byte, 24*80),
		Connected: true, ErrorRow: 23}}
	copy(h.scr.Data[80:], []byte{0x22, 0xC8, 0xC9, 0x27, 0xD7, 0xE6, 0x20})
	m.attach(h)
	const ms = cpuHz / 1000
	for i := 0; i < 2000; i++ {
		m.run(ms)
	}
	s := newPublisher().check(m, time.Now())
	if s == nil || s.Color || s.Colors != nil {
		t.Fatalf("mono snapshot has colour: %+v", s)
	}
	if !strings.HasPrefix(s.Text[1], " HI    ") {
		t.Fatalf("row 1 text %q (the password must be blank)", s.Text[1])
	}
	if c := s.Cells[(s.Cols+4)*3+2]; c&0x80 == 0 {
		t.Fatalf("password cell extra byte %02X, want bit 7", c)
	}
	if a := s.Cells[(s.Cols+1)*3+1]; a != 0x02 {
		t.Fatalf("high intensity attribute %02X, want 02", a)
	}
}
