package emu

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"ibm3486/internal/tn5250"
)

// TestScanCodesCalc: fn:Calc is left Alt + F1, pressed in that order and
// released in reverse.
func TestScanCodesCalc(t *testing.T) {
	if got := ScanCodes("fn:Calc", true); !bytes.Equal(got, []uint8{0x19, 0x07}) {
		t.Fatalf("fn:Calc press = % X, want 19 07", got)
	}
	if got := ScanCodes("fn:Calc", false); !bytes.Equal(got, []uint8{0xF0, 0x07, 0xF0, 0x19}) {
		t.Fatalf("fn:Calc release = % X, want F0 07 F0 19", got)
	}
}

// calcRig is a terminal at run time on an empty host screen, with
// helpers to press keys the way the page does (press, hold ~150 ms,
// release).
type calcRig struct {
	t    *testing.T
	m    *Machine
	host *host3486
}

func newCalcRig(t *testing.T, m *Machine) *calcRig {
	h := &host3486{scr: tn5250.ScreenState{Rows: 24, Cols: 80,
		Data: make([]byte, 24*80), Connected: true, ErrorRow: 23}}
	m.attach(h)
	r := &calcRig{t: t, m: m, host: h}
	r.step(2000) // until the station is online
	return r
}

// step emulates n ms.
func (r *calcRig) step(n int) {
	for i := 0; i < n; i++ {
		r.m.run(cpuHz / 1000)
	}
}

// fn sends a key event (browser code or fn:<Name>) down, holds it, and
// releases it, as the page's SETUP and CALC links do.
func (r *calcRig) fn(code string) {
	r.m.b.IO.Keyboard().Key(ScanCodes(code, true)...)
	r.step(150)
	r.m.b.IO.Keyboard().Key(ScanCodes(code, false)...)
	r.step(300)
}

// press presses and releases one set-3 key.
func (r *calcRig) press(c uint8) {
	r.m.b.IO.Keyboard().Key(c)
	r.step(100)
	r.m.b.IO.Keyboard().Key(0xF0, c)
	r.step(200)
}

func (r *calcRig) text() []string { return newPublisher().check(r.m, time.Now()).Text }

// status is the terminal's own status row (below the 24 host rows).
func (r *calcRig) status() string { return r.text()[24] }

// TestCalc3486: fn:Calc (Alt + F1) opens the 3486's calculator, which
// computes on the keypad; in it set-3 key 0B (the Roll Up key) opens its
// help page and F3 closes it; Alt + F1 again closes the calculator.
// Nothing reaches the host.
func TestCalc3486(t *testing.T) {
	r := newCalcRig(t, boot3486Machine(t, ""))
	if strings.HasPrefix(r.status(), "CALC") {
		t.Fatal("calculator open before the key")
	}
	r.fn("fn:Calc")
	if !strings.HasPrefix(r.status(), "CALC") {
		t.Fatalf("fn:Calc did not open the calculator: status %q", r.status())
	}
	// keypad 1 2, keypad 7C (minus in the calculator), keypad 3, Enter
	for _, c := range []uint8{0x69, 0x72, 0x7C, 0x7A, 0x79} {
		r.press(c)
	}
	// the status row shows the expression and, further right, its result
	if !strings.Contains(r.status(), "12-3") || !strings.Contains(r.status(), " 9 ") {
		t.Fatalf("12-3: status %q", r.status())
	}
	r.press(0x0B)
	if got := strings.TrimSpace(r.text()[0]); !strings.HasPrefix(got, "Calculator Help Information") {
		t.Fatalf("help page row 0 %q", got)
	}
	// the help page fits the 79 usable columns
	for i, l := range r.text()[:24] {
		if n := len([]rune(strings.TrimRight(l, " "))); n > 79 {
			t.Fatalf("help row %d is %d columns", i, n)
		}
	}
	if !strings.Contains(r.text()[23], "Alt+F1=Exit Calculator") {
		t.Fatalf("help row 23 %q", r.text()[23])
	}
	r.press(0x17) // F3
	if got := strings.TrimSpace(r.text()[0]); got != "" {
		t.Fatalf("F3 left the help page up: %q", got)
	}
	r.fn("fn:Calc")
	if strings.HasPrefix(r.status(), "CALC") {
		t.Fatalf("second fn:Calc did not close the calculator: status %q", r.status())
	}
	if len(r.host.typed) != 0 || len(r.host.keys) != 0 {
		t.Fatalf("host got typed %q keys %v", string(r.host.typed), r.host.keys)
	}
	// the terminal still types to the host afterwards
	r.press(0x1C) // A
	if string(r.host.typed) != "a" {
		t.Fatalf("after the calculator the host got %q", string(r.host.typed))
	}
}

// TestCalc3477: the 3477 has no calculator; fn:Calc changes nothing on
// its screen and sends nothing to the host.
func TestCalc3477(t *testing.T) {
	if _, err := os.Stat("../../ibm3477_part1.bin"); err != nil {
		t.Skip("3477 ROM not present")
	}
	m, err := NewMonitor("3477", "", os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	m.b.Run(450_000_000)
	r := newCalcRig(t, m)
	before := strings.Join(r.text(), "\n")
	r.fn("fn:Calc")
	if after := strings.Join(r.text(), "\n"); after != before {
		t.Fatalf("screen changed:\n%s", after)
	}
	if len(r.host.typed) != 0 || len(r.host.keys) != 0 {
		t.Fatalf("host got typed %q keys %v", string(r.host.typed), r.host.keys)
	}
	r.press(0x1C)
	if string(r.host.typed) != "a" {
		t.Fatalf("after fn:Calc the host got %q", string(r.host.typed))
	}
}
