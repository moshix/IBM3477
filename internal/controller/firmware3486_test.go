package controller

import (
	"strings"
	"testing"
	"time"

	"ibm3486/internal/board"
	"ibm3486/internal/tn5250"
)

// The IBM 3486/3487 firmware (IBM3486.bin) with the workstation
// controller: the station comes up, shows host screens, reports keys, and
// encodes attributes and colours as board.Cells3486 describes.

// screenRow returns row r of the board's screen as text.
func screenRow(b *board.Board, r int) string {
	_, cols, _, cells := b.Video.Screen()
	line := make([]rune, cols)
	for c := range line {
		e := cells[(r*cols+c)*3]
		ru := tn5250.EBCDICToRune("37", e)
		if e == 0 || ru < 0x20 {
			ru = ' '
		}
		line[c] = ru
	}
	return string(line)
}

// TestFirmware3486HostScreen: a host screen arrives on the screen with
// every monitor.
func TestFirmware3486HostScreen(t *testing.T) {
	for _, m := range []*board.Model{&board.Model3486, &board.Model3486Mono, &board.Model3486BA} {
		r := newFirmwareRigFor(t, m)
		fillScreen(r.h, 24, 80)
		r.step(2000)
		checkStation(t, r, 24, 80)
		if got := screenRow(r.b, 0); !strings.HasPrefix(got, "TOPLEFT") {
			t.Fatalf("straps %02X: row 0 %q", m.Straps, got)
		}
	}
}

// attributeRow puts every 5250 attribute 0x20-0x3F, each followed by the
// letter A, on host row 2 and returns the station cell of each A.
func attributeRow(t *testing.T, m *board.Model) (cells [32][3]byte) {
	r := newFirmwareRigFor(t, m)
	for a := 0; a < 32; a++ {
		r.h.scr.Data[160+2*a] = byte(0x20 + a)
		r.h.scr.Data[160+2*a+1] = 0xC1
	}
	r.step(1000)
	_, cols, _, raw := r.b.Video.Screen()
	for a := range cells {
		j := (2*cols + 2*a + 1) * 3
		copy(cells[a][:], raw[j:j+3])
	}
	return cells
}

// TestFirmware3486Attributes: on the monochrome monitors the attribute
// byte is the 5250 attribute's low 5 bits, non-display fields are 20 (30
// with column separators).
func TestFirmware3486Attributes(t *testing.T) {
	for _, m := range []*board.Model{&board.Model3486Mono, &board.Model3486BA} {
		checkMonoAttributes(t, attributeRow(t, m))
	}
}

func checkMonoAttributes(t *testing.T, cells [32][3]byte) {
	t.Helper()
	for a, c := range cells {
		want := byte(a)
		if a&7 == 7 {
			want = 0x20 | byte(a)&0x10
		}
		if c[0] != 0xC1 || c[1] != want {
			t.Errorf("attribute %02X: cell % X, want attribute byte %02X", 0x20+a, c, want)
		}
	}
}

// TestFirmware3487Colours: on the colour 3487 HC the colour goes to the third
// cell byte (bit 3 red, 2 green, 1 blue) and the attribute byte keeps
// reverse, underline, blink and column separators (board.Cells3486).
func TestFirmware3487Colours(t *testing.T) {
	cells := attributeRow(t, &board.Model3486)
	// 5250 colour attributes 0x20-0x3F: colour, then the attribute byte
	// expected for +0 .. +6 (+7 is non-display)
	colour := map[int]byte{0x20: 0x04, 0x22: 0x0E, 0x28: 0x08, 0x2A: 0x08,
		0x30: 0x06, 0x32: 0x0C, 0x38: 0x0A, 0x3A: 0x02}
	for a, c := range cells {
		attr := 0x20 + a
		if attr&7 == 7 {
			if c[1] != 0x20|byte(attr)&0x10 {
				t.Errorf("non-display %02X: cell % X", attr, c)
			}
			continue
		}
		col, ok := colour[attr&^0x05]
		if !ok {
			t.Fatalf("no colour for %02X", attr)
		}
		// reverse, underline; column separators only on turquoise and
		// yellow (0x30-0x36), as in the 5250 colour attribute table
		want := byte(attr) & 0x05
		if attr >= 0x30 && attr < 0x38 {
			want |= 0x10
		}
		if attr&0x1A == 0x0A {
			want |= 0x08 // red 2A-2E: blink
		}
		if c[2] != col || c[1] != want {
			t.Errorf("attribute %02X: cell % X, want attribute %02X colour %02X", attr, c, want, col)
		}
	}
}

// TestFirmware3486Wide: the 3486 BA stays at 24x80 (it has no 27x132
// mode); the 3487 monitors show a 27x132 host screen and switch back.
func TestFirmware3486Wide(t *testing.T) {
	r := newFirmwareRigFor(t, &board.Model3486BA)
	fillScreen(r.h, 27, 132)
	r.step(3000)
	if rows, cols, _, _ := r.b.Video.Screen(); rows != 25 || cols != 80 {
		t.Fatalf("3486 BA screen %dx%d after 27x132", rows, cols)
	}
	for _, m := range []*board.Model{&board.Model3486, &board.Model3486Mono} {
		r = newFirmwareRigFor(t, m)
		fillScreen(r.h, 27, 132)
		r.step(3000)
		checkStation(t, r, 27, 132)
		if w := r.b.Video.CellWidth(132); w != 8 {
			t.Fatalf("132-column cell width %d", w)
		}
		_, _, ch, _ := r.b.Video.Screen()
		f := r.b.Video.Font()
		t.Logf("straps %02X: 27x132 cell height %d, rule % X | % X", m.Straps, ch,
			f[0x4000+0x0C*32:0x4000+0x0C*32+ch], f[0x6000+0x0C*32:0x6000+0x0C*32+ch])
		fillScreen(r.h, 24, 80)
		r.step(3000)
		checkStation(t, r, 24, 80)
		_, _, ch, _ = r.b.Video.Screen()
		f = r.b.Video.Font()
		t.Logf("straps %02X: 24x80 cell height %d, rule % X | % X", m.Straps, ch,
			f[0x4000+0x0C*32:0x4000+0x0C*32+ch], f[0x6000+0x0C*32:0x6000+0x0C*32+ch])
	}
}

// TestFirmware3486Keys: the 3486 firmware turns the 122-key keyboard's
// set-3 codes into the same twinax key codes as the 3477, and every
// function and character reaches the host.
func TestFirmware3486Keys(t *testing.T) {
	// separate rigs: the translation check toggles Caps Lock
	checkKeyTranslation(t, newFirmwareRigFor(t, &board.Model3486))
	checkKeysReachHost(t, newFirmwareRigFor(t, &board.Model3486))
}

// TestFirmware3486Sound: key clicks and the host alarm use the 3477's
// speaker registers 0x20010/0x20011 on the 3486 firmware as well.
func TestFirmware3486Sound(t *testing.T) {
	checkKeyClick(t, newFirmwareRigFor(t, &board.Model3486))
	checkHostAlarm(t, newFirmwareRigFor(t, &board.Model3486))
}

// displayPrinterSetup3486 is the 3486's default setup memory switched to
// Terminal Mode Display-Printer (0x566 = 3), printer address 1 (0x564/5),
// with the check byte 0x600 recomputed. The firmware then puts the
// printer station on twinax channel 1 (0x20008 = 08).
func displayPrinterSetup3486() []uint8 {
	nv := append([]uint8(nil), board.Model3486.DefaultNVRAM...)
	at := func(a uint32) *uint8 { return &nv[a-0x280] }
	*at(0x566) = 3
	*at(0x564), *at(0x565) = 1, 0xE9
	var sum uint8
	for a := uint32(0x566); a < 0x600; a++ {
		sum += *at(a)
	}
	*at(0x600) = 0xEA - sum
	return nv
}

// TestFirmware3486PrintKeyLocalCopy: in Display-Printer mode the Print
// key prints the screen through the 3486's printer station and printer
// port, as on the 3477.
func TestFirmware3486PrintKeyLocalCopy(t *testing.T) {
	r := newPrinterRigFor(t, &board.Model3486, displayPrinterSetup3486(), true)
	if a := r.b.IO.Read(0x08); a != 0x08 {
		t.Fatalf("station addresses 0x20008 = %02X, want 08", a)
	}
	checkPrintKeyLocalCopy(t, r)
}

// setup3486 is m's default setup memory with Setup choices changed (setup
// address -> stored value) and the check byte 0x600 recomputed, as the
// firmware's Setup stores them (Setup input devices: 0x5B8 Click 1 Yes 2
// No, 0x5B9 Volume 1 Off .. 6 High, 0x5BA Rate 1 Normal 2 Fast, 0x5BB
// Delay 1 Short 2 Normal 3 Long).
func setup3486(m *board.Model, set map[uint32]uint8) *board.Model {
	mm := *m
	nv := append([]uint8(nil), m.DefaultNVRAM...)
	for a, v := range set {
		nv[a-0x280] = v
	}
	var sum uint8
	for a := uint32(0x566); a < 0x600; a++ {
		sum += nv[a-0x280]
	}
	nv[0x600-0x280] = 0xEA - sum
	mm.DefaultNVRAM = nv
	return &mm
}

// typeKeys types a and b and returns the clicks and the volumes seen.
func typeKeys(r *firmwareRig) (clicks uint32, vols map[uint8]bool) {
	before := r.b.IO.Sound().Clicks
	vols = map[uint8]bool{}
	kb := r.b.IO.Keyboard()
	for _, k := range []uint8{0x1C, 0x32} {
		kb.Key(k)
		for i := 0; i < 60; i++ {
			r.step(1)
			if s := r.b.IO.Sound(); s.Clicks != before {
				vols[s.Volume] = true
			}
		}
		kb.Key(0xF0, k)
		r.step(60)
	}
	return r.b.IO.Sound().Clicks - before, vols
}

// TestFirmware3486KeyClickSetup: Setup input devices > Keyboard Clicker
// and Keyboard Typematic take effect on every monitor: Click No or
// Volume Off give no clicks, the volume follows the choice, and the
// typematic choice reaches the keyboard (F3 command, Snapshot repeat
// timing). Click No is also set through the Setup screens once.
func TestFirmware3486KeyClickSetup(t *testing.T) {
	for _, m := range []*board.Model{&board.Model3486, &board.Model3486Mono, &board.Model3486BA} {
		r := newFirmwareRigFor(t, m)
		if n, _ := typeKeys(r); n != 2 {
			t.Fatalf("straps %02X: %d clicks with Click Yes, want 2", m.Straps, n)
		}
		// Online Setup > Setup input devices > Click: No, F3, F3
		for _, k := range []uint8{0x01, 0x60, 0x60, 0x60, 0x60, 0x58, 0x6A, 0x29, 0x17, 0x17} {
			r.tap(k, false)
			r.step(200)
		}
		if n, _ := typeKeys(r); n != 0 {
			t.Fatalf("straps %02X: %d clicks after Setup Click No", m.Straps, n)
		}
		if nv := r.b.SaveNVRAM(); nv[0x5B8-0x280] != 2 {
			t.Fatalf("straps %02X: click choice %d stored", m.Straps, nv[0x5B8-0x280])
		}
	}
	m := &board.Model3486BA
	var last uint8
	for vol := uint8(1); vol <= 6; vol++ {
		r := newFirmwareRigFor(t, setup3486(m, map[uint32]uint8{0x5B9: vol}))
		n, vols := typeKeys(r)
		if vol == 1 {
			if n != 0 {
				t.Fatalf("Volume Off: %d clicks", n)
			}
			continue
		}
		if n != 2 || len(vols) != 1 {
			t.Fatalf("volume %d: %d clicks, volumes %v", vol, n, vols)
		}
		for v := range vols {
			if v <= last {
				t.Fatalf("volume choice %d gives %d, not above %d", vol, v, last)
			}
			last = v
		}
	}
	if last != 31 {
		t.Fatalf("High click volume %d, want 31", last)
	}
	for _, c := range []struct {
		set           map[uint32]uint8
		delay, period time.Duration
	}{
		{map[uint32]uint8{}, 500 * time.Millisecond, 100080 * time.Microsecond},
		{map[uint32]uint8{0x5BA: 2, 0x5BB: 1}, 250 * time.Millisecond, 50040 * time.Microsecond},
		{map[uint32]uint8{0x5BB: 3}, time.Second, 100080 * time.Microsecond},
	} {
		r := newFirmwareRigFor(t, setup3486(m, c.set))
		d, p, ok := r.b.IO.Keyboard().Typematic()
		if !ok || d != c.delay || p != c.period {
			t.Fatalf("%v: typematic %v %v (ok %v), want %v %v", c.set, d, p, ok, c.delay, c.period)
		}
	}
}

// TestFirmwareSetupOnePress: one press of the Setup key (set-3 01, held
// 130 ms as the page's SETUP link does) opens Online Setup, on the 3477
// and on every 3486 monitor, with the host session connected and while
// it is not, and again after leaving Setup with F3.
func TestFirmwareSetupOnePress(t *testing.T) {
	for _, m := range []*board.Model{&board.Model3477, &board.Model3486, &board.Model3486Mono, &board.Model3486BA} {
		for _, connected := range []bool{true, false} {
			r := newFirmwareRigFor(t, m)
			r.h.scr.Connected = connected
			r.step(500)
			press := func() bool {
				kb := r.b.IO.Keyboard()
				kb.Key(0x01)
				r.step(130)
				kb.Key(0xF0, 0x01)
				r.step(1500)
				rows, _, _, _ := r.b.Video.Screen()
				for i := 0; i < rows; i++ {
					if strings.Contains(screenRow(r.b, i), "Online Setup") {
						return true
					}
				}
				return false
			}
			if !press() {
				t.Fatalf("%s straps %02X connected %v: one press did not open Setup", m.Name, m.Straps, connected)
			}
			r.tap(0x17, false) // F3 = Exit
			r.step(1500)
			if !press() {
				t.Fatalf("%s straps %02X connected %v: second visit needed two presses", m.Name, m.Straps, connected)
			}
		}
	}
}
