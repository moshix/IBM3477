package board

import (
	"os"
	"strings"
	"testing"

	"ibm3486/internal/tn5250"
)

// boot3486 boots model m (3486 or 3487) with the given NVRAM image (nil:
// the model's default) for the given number of cycles.
func boot3486(t *testing.T, m *Model, nv []uint8, cycles uint64) *Board {
	t.Helper()
	needROM(t, "IBM3486.bin")
	mm := *m
	if nv != nil {
		mm.DefaultNVRAM = nil
	}
	b, err := New(&mm, os.DirFS(romDir))
	if err != nil {
		t.Fatal(err)
	}
	if nv != nil {
		if err := b.LoadNVRAM(nv); err != nil {
			t.Fatal(err)
		}
	}
	b.Run(cycles)
	return b
}

// screenLines returns the screen as text rows.
func screenLines(b *Board) []string {
	rows, cols, _, cells := b.Video.Screen()
	out := make([]string, rows)
	for r := range out {
		line := make([]rune, cols)
		for c := range line {
			e := cells[(r*cols+c)*3]
			ru := tn5250.EBCDICToRune("37", e)
			if e == 0 || ru < 0x20 {
				ru = ' '
			}
			line[c] = ru
		}
		out[r] = strings.TrimRight(string(line), " ")
	}
	return out
}

func screenHas(b *Board, s string) bool {
	for _, l := range screenLines(b) {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

// tapKey presses and releases a set-3 key and lets the firmware react.
func tapKey(b *Board, code uint8) {
	kb := b.IO.Keyboard()
	kb.Key(code)
	b.Run(3_000_000)
	kb.Key(0xF0, code)
	b.Run(40_000_000)
}

// monitors3486 are the 3486 model's monitor variants with the display
// type (0x504/0x505) and power-on logo each one gets.
var monitors3486 = []struct {
	m          *Model
	typ, sub   uint8
	logo, name string
}{
	{&Model3486, 6, 2, "3487 Control Program", "colour 3487 HC"},
	{&Model3486Mono, 3, 1, "3487 Control Program", "mono 3487 HG"},
	{&Model3486BA, 2, 1, "3486 Control Program", "3486 BA"},
}

// TestBoot3486PassesPOST: with the default setup memory every monitor
// variant runs all its POST tests on the emulated hardware (RAM, ROM sum,
// the expansion check, twinax wrap, video analyser and sync timing, both
// keyboard-port wraps, setup sums), shows its logo, and starts the run
// time: LED 0x20010 cleared, no POST error code in 0x51E/0x51F, the
// normal screen with only the row/column indicator, the cursor at row 0.
func TestBoot3486PassesPOST(t *testing.T) {
	for _, v := range monitors3486 {
		b := boot3486(t, v.m, nil, 0)
		logo := false
		for i := 0; i < 40 && !logo; i++ {
			b.Run(5_000_000)
			logo = screenHas(b, v.logo)
		}
		if !logo {
			t.Fatalf("%s: no logo %q", v.name, v.logo)
		}
		b.Run(450_000_000 - b.CPU.Cycles)
		mem := b.Mem()
		if led := b.IO.LED(); led != 0 {
			t.Fatalf("%s: LED/error register %02X", v.name, led)
		}
		if mem[0x51F] != 0 || mem[0x51E] != 0 {
			t.Fatalf("%s: POST error bits 51E/51F = %02X %02X", v.name, mem[0x51E], mem[0x51F])
		}
		if mem[0x504] != v.typ || mem[0x505] != v.sub {
			t.Fatalf("%s: display type %d/%d, want %d/%d", v.name, mem[0x504], mem[0x505], v.typ, v.sub)
		}
		lines := screenLines(b)
		if len(lines) != 25 || strings.TrimSpace(lines[24]) != "1/80" {
			t.Fatalf("%s: status row %q (%d rows), want the row/column indicator", v.name, lines[len(lines)-1], len(lines))
		}
		for _, l := range lines[:24] {
			if strings.TrimSpace(l) != "" {
				t.Fatalf("%s: screen not blank: %q", v.name, l)
			}
		}
		if r, c, on := b.Video.Cursor(); !on || r != 0 || c != 79 {
			t.Fatalf("%s: cursor %d,%d on=%v", v.name, r, c, on)
		}
		// the keyboard handler went to vector 0Eh (3477-compatible board)
		if seg := uint32(mem[0x3A]) | uint32(mem[0x3B])<<8; seg != 0xE000 {
			t.Fatalf("%s: vector 0Eh segment %04X, want E000 (run-time keyboard handler)", v.name, seg)
		}
	}
}

// TestBoot3486NoSetupOpensOfflineSetup: from all-zero setup memory the
// firmware resets the selections and opens Offline Setup, like the 3477.
func TestBoot3486NoSetupOpensOfflineSetup(t *testing.T) {
	b := boot3486(t, &Model3486, make([]uint8, 0xB00), 350_000_000)
	for _, want := range []string{"Offline Setup", "Customize workstation",
		"Selections have been reset to the IBM default values."} {
		if !screenHas(b, want) {
			t.Fatalf("no %q on the screen:\n%s", want, strings.Join(screenLines(b), "\n"))
		}
	}
}

// TestDefault3486Setup: the default images pass the checks of POST test
// 8 (F000:44F8) and do not change when the firmware boots with them
// (apart from the power-on counter and POST state).
func TestDefault3486Setup(t *testing.T) {
	if testing.Short() {
		t.Skip("boots the firmware three times")
	}
	for _, v := range monitors3486 {
		m := v.m
		img := m.DefaultNVRAM
		at := func(a uint32) uint8 { return img[a-0x280] }
		sum := func(lo, hi uint32) (s uint8) {
			for a := lo; a < hi; a++ {
				s += at(a)
			}
			return s
		}
		if len(img) != int(m.NVRAM.End-m.NVRAM.Start) {
			t.Fatalf("%s: image %d bytes", v.name, len(img))
		}
		if sum(0x566, 0x601) != 0xEA || sum(0x648, 0x652) != 0xEA || sum(0xD00, 0xD80) != 0xEA {
			t.Fatalf("%s: check bytes wrong", v.name)
		}
		for a := uint32(0x560); a < 0x566; a += 2 {
			if at(a)+at(a+1) != 0xEA {
				t.Fatalf("%s: address pair at %X", v.name, a)
			}
		}
		b := boot3486(t, m, nil, 450_000_000)
		got := b.SaveNVRAM()
		for i := range got {
			a := uint32(0x280 + i)
			if got[i] != img[i] && !(a >= 0x2F4 && a < 0x2F8) && !(a >= 0x500 && a < 0x560) {
				t.Fatalf("%s: firmware changed setup byte %X: %02X -> %02X", v.name, a, img[i], got[i])
			}
		}
		if got[0x2F4-0x280] != 1 {
			t.Fatalf("%s: power-on counter %d, want 1", v.name, got[0x2F4-0x280])
		}
	}
}

// TestSetupKey3486 opens Online Setup with the set-3 key 01 at run time,
// as on the 3477, and F3 leaves it.
func TestSetupKey3486(t *testing.T) {
	if testing.Short() {
		t.Skip("boots the firmware and drives Setup")
	}
	b := boot3486(t, &Model3486BA, nil, 450_000_000)
	tapKey(b, 0x01)
	if !screenHas(b, "Online Setup") || !screenHas(b, "Setup display") {
		t.Fatalf("Setup key did not open Online Setup:\n%s", strings.Join(screenLines(b), "\n"))
	}
	tapKey(b, 0x17) // F3 = Exit
	if screenHas(b, "Online Setup") {
		t.Fatal("F3 did not leave Online Setup")
	}
}

// TestBoot3487Colour: with the colour monitor (straps 0x4C, 3487 HC) the
// run time keeps a colour per cell; Online Setup display has the Color
// Mapping page.
func TestBoot3487Colour(t *testing.T) {
	if testing.Short() {
		t.Skip("boots the firmware and drives Setup")
	}
	b := boot3486(t, &Model3486, nil, 450_000_000)
	if led := b.IO.LED(); led != 0 || b.Mem()[0x504] != 6 {
		t.Fatalf("LED %02X, display type %d", led, b.Mem()[0x504])
	}
	tapKey(b, 0x01) // Setup
	tapKey(b, 0x58) // Enter: Setup display
	tapKey(b, 0x3F) // F8: page 2
	tapKey(b, 0x3F) // F8: page 3
	if !screenHas(b, "Color Mapping") {
		t.Fatalf("no Color Mapping page:\n%s", strings.Join(screenLines(b), "\n"))
	}
	_, cols, _, cells := b.Video.Screen()
	colors := b.Video.Normalize(cells, cols, nil)
	if len(colors) != len(cells)/3 {
		t.Fatalf("%d colours for %d cells", len(colors), len(cells)/3)
	}
	// the title is blue, the text green (row 0 / row 2)
	if c := colors[0*cols+31]; c != ColorBlue {
		t.Fatalf("title colour %d, want blue", c)
	}
	if c := colors[2*cols+0]; c != ColorGreen {
		t.Fatalf("text colour %d, want green", c)
	}
}

// TestNormalize3486 checks the cell conversion on hand-made cells.
func TestNormalize3486(t *testing.T) {
	v := &Video{b: &Board{Model: &Model3486BA}}
	// two rows of one column: a non-display host cell, then the status row
	cells := []byte{0xC1, 0x30, 0x00, 0x40, 0x81, 0x04}
	if c := v.Normalize(cells, 1, nil); c != nil {
		t.Fatal("colours on a monochrome display")
	}
	if cells[1] != 0x10 || cells[2] != 0x80 || cells[4] != 0x81 || cells[5] != 0 {
		t.Fatalf("mono: % X", cells)
	}
	v = &Video{b: &Board{Model: &Model3486}}
	// red blinking underlined, then yellow reverse, then status row
	cells = []byte{0xC1, 0x0C, 0x08, 0xC2, 0x01, 0x0C, 0x40, 0x01, 0x0E}
	c := v.Normalize(cells, 1, nil)
	if len(c) != 3 || c[0] != ColorRed || c[1] != ColorYellow || c[2] != ColorWhite {
		t.Fatalf("colours %v", c)
	}
	// red blinking underlined = 5250 2E; yellow reverse without the raw
	// column-separator bit (as on Setup screens) = 23, no separators
	if cells[1] != 0x0E || cells[4] != 0x03 || cells[7] != 0x01 {
		t.Fatalf("colour attributes % X", cells)
	}
	// the 3477 format is left alone
	v = &Video{b: &Board{Model: &Model3477}}
	cells = []byte{0xC1, 0x27, 0x80}
	if v.Normalize(cells, 1, nil) != nil || cells[1] != 0x27 || cells[2] != 0x80 {
		t.Fatal("3477 cells changed")
	}
}

// TestPowerOnSetup3486: a key held during POST (typematic repeats every
// 20M cycles here) opens Offline Setup with the stored values kept, as on
// the 3477. The firmware looks for it at about 45M-95M cycles (6-13 s).
func TestPowerOnSetup3486(t *testing.T) {
	b := boot3486(t, &Model3486, nil, 0)
	kb := b.IO.Keyboard()
	for i := 0; i < 10; i++ {
		kb.Key(0x29)
		b.Run(20_000_000)
	}
	kb.Key(0xF0, 0x29)
	b.Run(250_000_000)
	if !screenHas(b, "Offline Setup") || screenHas(b, "Selections have been reset") {
		t.Fatalf("no Offline Setup with kept values:\n%s", strings.Join(screenLines(b), "\n"))
	}
}

// TestCursor3486: the 3487 defaults (both monitors) give a blinking block
// cursor; the 3486 BA keeps IBM's steady underline.
func TestCursor3486(t *testing.T) {
	if testing.Short() {
		t.Skip("boots the firmware three times")
	}
	for _, v := range monitors3486 {
		img := v.m.DefaultNVRAM
		wantBlock := v.m != &Model3486BA
		if (img[0x59D-0x280] == 2) != wantBlock || (img[0x59E-0x280] == 1) != wantBlock {
			t.Fatalf("%s: cursor choices %02X %02X", v.name, img[0x59D-0x280], img[0x59E-0x280])
		}
		b := boot3486(t, v.m, nil, 450_000_000)
		block, blink, ok := b.Video.CursorShape()
		if !ok || block != wantBlock || blink != wantBlock {
			t.Fatalf("%s: cursor block=%v blink=%v (ok %v), want %v", v.name, block, blink, ok, wantBlock)
		}
	}
}

// TestSetupSelectionBright: on Setup display the current choices (Alarm
// volume 3, Cursor Style) are high intensity (5250 bit 02) after
// Normalize on the monochrome monitors (attribute 02 in video RAM). The
// colour monitor shows them yellow, the other choices white.
func TestSetupSelectionBright(t *testing.T) {
	if testing.Short() {
		t.Skip("boots the firmware three times")
	}
	for _, v := range monitors3486 {
		b := boot3486(t, v.m, nil, 450_000_000)
		tapKey(b, 0x01) // Setup
		tapKey(b, 0x58) // Enter: Setup display
		rows, cols, _, cells := b.Video.Screen()
		colors := b.Video.Normalize(cells, cols, nil)
		lines := screenLines(b)
		if rows < 10 || !strings.Contains(lines[5], "Alarm volume") {
			t.Fatalf("%s: not on Setup display:\n%s", v.name, strings.Join(lines, "\n"))
		}
		// cell returns the attribute and colour of word's first letter
		cell := func(r int, word string) (uint8, uint8) {
			// column = rune index (the choice end markers FF decode to
			// U+009F, two bytes in UTF-8)
			c := strings.Index(lines[r], word)
			if c < 0 {
				t.Fatalf("%s: no %q on row %d", v.name, word, r)
			}
			c = len([]rune(lines[r][:c]))
			if word[0] == ' ' {
				c++
			}
			col := uint8(ColorNone)
			if colors != nil {
				col = colors[r*cols+c]
			}
			return cells[(r*cols+c)*3+1], col
		}
		style := "Underline"
		if v.m != &Model3486BA {
			style = "Block"
		}
		// row 5 " 3" is the default alarm volume, row 8 the cursor style
		for _, w := range []struct {
			row      int
			word     string
			selected bool
		}{{5, " 3", true}, {8, style, true}, {5, "High", false}} {
			a, c := cell(w.row, w.word)
			switch {
			case v.m.Color && a&0x10 != 0:
				// Setup's yellow choices have no column separators
				t.Errorf("%s: %q attribute %02X has column separators", v.name, w.word, a)
			case v.m.Color && w.selected && c != ColorYellow,
				v.m.Color && !w.selected && c != ColorWhite:
				t.Errorf("%s: %q colour %d (selected %v)", v.name, w.word, c, w.selected)
			case !v.m.Color && (a&0x02 != 0) != w.selected:
				t.Errorf("%s: %q attribute %02X (selected %v)", v.name, w.word, a, w.selected)
			}
		}
	}
}

// TestPowerOnAgain3486: power on, reach the run time, save the setup
// memory, power on again with it: the logo appears and POST passes again
// on every monitor. The colour monitor used to stop the second time with
// "D" (POST test 1, "FOS") because the monitor's EEPROM was erased at
// every power-on (Default3487HCEEPROM).
func TestPowerOnAgain3486(t *testing.T) {
	for _, v := range monitors3486 {
		nv := boot3486(t, v.m, nil, 450_000_000).SaveNVRAM()
		for n := 2; n <= 3; n++ {
			b := boot3486(t, v.m, nv, 0)
			checkPowerOn(t, b, v.logo, v.name)
			if got := b.Mem()[0x2F4]; got != uint8(n) {
				t.Fatalf("%s: power-on counter %d, want %d", v.name, got, n)
			}
			nv = b.SaveNVRAM()
		}
	}
}

// TestPowerOnAfterFOS3486: a setup memory saved by a colour terminal
// that had stopped with the "FOS" error (erased monitor EEPROM: what
// earlier builds saved) powers on normally.
func TestPowerOnAfterFOS3486(t *testing.T) {
	nv := append([]uint8(nil), Model3486.DefaultNVRAM...)
	nv[0x2F4-0x280] = 1 // not the first power-on: POST test 1 runs
	b := boot3486(t, &Model3486, nv, 0)
	b.I2C.LoadEEPROM(make([]uint8, EEPROMSize)) // the old, erased EEPROM
	b.Run(450_000_000)
	if b.Mem()[0x51E]&0x80 == 0 || !screenHas(b, "D") {
		t.Fatal("erased monitor EEPROM did not reproduce the FOS stop")
	}
	checkPowerOn(t, boot3486(t, &Model3486, b.SaveNVRAM(), 0), "3487 Control Program", "after FOS")
}

// checkPowerOn runs a freshly powered board: the logo shows, then POST
// passes and the run time shows the row/column indicator.
func checkPowerOn(t *testing.T, b *Board, logo, name string) {
	t.Helper()
	seen := false
	for i := 0; i < 40 && !seen; i++ {
		b.Run(5_000_000)
		seen = screenHas(b, logo)
	}
	if !seen {
		t.Fatalf("%s: no logo %q:\n%s", name, logo, strings.Join(screenLines(b), "\n"))
	}
	b.Run(450_000_000 - b.CPU.Cycles)
	if led, e := b.IO.LED(), b.Mem()[0x51E]; led != 0 || e != 0 {
		t.Fatalf("%s: LED %02X, POST error bits 51E %02X", name, led, e)
	}
	if l := screenLines(b); strings.TrimSpace(l[len(l)-1]) != "1/80" {
		t.Fatalf("%s: status row %q", name, l[len(l)-1])
	}
}

// TestSetupKept3486: Setup changes survive power off/on on every monitor
// when the setup memory (and, for the colour monitor, its EEPROM) is
// carried over, as the emulator's nvram.bin and monitor-3487hc.bin do.
// Changed: Cursor Style -> Underline, Alarm volume -> High, and on the
// colour monitor Color Mapping Red -> Green (Setup display page 3).
func TestSetupKept3486(t *testing.T) {
	if testing.Short() {
		t.Skip("boots the firmware six times")
	}
	for _, v := range monitors3486 {
		b := boot3486(t, v.m, nil, 450_000_000)
		for _, k := range []uint8{0x01, 0x58, // Setup, Setup display
			0x60, 0x29, // Down to Cursor Style Underline, select
			0x63, 0x6A, 0x6A, 0x6A, 0x6A, 0x6A, 0x29} { // Up to Off, Right x5 to High, select
			tapKey(b, k)
		}
		if v.m.Color {
			for _, k := range []uint8{0x3F, 0x3F, 0x6A, 0x29} { // F8 F8, Red -> Green
				tapKey(b, k)
			}
		}
		tapKey(b, 0x17) // F3 = Save and Exit
		b.Run(100_000_000)
		nv, ee := b.SaveNVRAM(), b.I2C.SaveEEPROM()

		b = boot3486(t, v.m, nv, 0)
		b.I2C.LoadEEPROM(ee)
		checkPowerOn(t, b, v.logo, v.name)
		if block, _, _ := b.Video.CursorShape(); block {
			t.Errorf("%s: cursor still a block after power-on", v.name)
		}
		tapKey(b, 0x01)
		tapKey(b, 0x58)
		_, cols, _, cells := b.Video.Screen()
		colors := b.Video.Normalize(cells, cols, nil)
		lines := screenLines(b)
		// selected tells whether choice word (searched from column 28 on,
		// past the labels) is the current one
		selected := func(r int, word string) bool {
			line := []rune(lines[r])
			c := strings.Index(string(line[28:]), word)
			if c < 0 {
				t.Fatalf("%s: no %q on row %d:\n%s", v.name, word, r, strings.Join(lines, "\n"))
			}
			c = 28 + len([]rune(string(line[28:])[:c]))
			if v.m.Color {
				return colors[r*cols+c] == ColorYellow
			}
			return cells[(r*cols+c)*3+1]&0x02 != 0
		}
		if !selected(5, "High") || !selected(8, "Underline") {
			t.Errorf("%s: alarm volume High / cursor Underline not kept", v.name)
		}
		if v.m.Color {
			tapKey(b, 0x3F)
			tapKey(b, 0x3F)
			_, cols, _, cells = b.Video.Screen()
			colors = b.Video.Normalize(cells, cols, nil)
			lines = screenLines(b)
			if !selected(6, "Green") || selected(6, "Red") {
				t.Errorf("%s: Color Mapping Red -> Green not kept", v.name)
			}
		}
	}
}
