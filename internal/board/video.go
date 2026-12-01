package board

import "ibm3486/internal/cpu"

// Video is the display gate array (CRTC) at 0x20100-0x201FF.
type Video struct {
	b     *Board
	regs  [0x100]uint8
	known [0x100]bool

	// frame timing: a 60 Hz frame at the CPU clock, with vertical sync
	// asserted for the last vsyncCycles of each frame
	frameCycles int
	vsyncCycles int
	pos         int

	// engineBusy is set while a range operation started through
	// 0x20138 is in progress (see engineStart)
	engineBusy bool
}

// cpuHz is the 8088 clock. The board crystal is 59.8185 MHz (MAME notes);
// an N8088-2 at crystal/8 runs at about 7.48 MHz.
const cpuHz = 59818500 / 8

// statusReg is the CRTC status register (0x2012F); bit 3 toggles with
// vertical sync (the firmware waits on it before touching video RAM).
const statusReg = 0x2F

// reg2ndPortCtl (0x20145) belongs to a second keyboard-style serial port
// of the 3486 board, most likely the mouse port (POST test 10, F000:4C5D,
// reports its wrap failure as "MWP", the keyboard's as "KWP"): 0x20144 data, 0x20145 control (write 2 = release, 3
// = inhibit, like 0x20013) and status, 0x20146 acknowledge (F000:1903-
// 19A1). Its status bit 7 tells the 3486 ROM which board it runs on: set,
// the keyboard interrupt is vector 0Eh and the second port 0Dh
// (F000:1692-169D, 1925-1932); clear, 0Fh and 0Eh. The same bit selects
// the twinax set-up: with it clear, POST test 4 also wraps a third
// station channel at RAM 0x1A0 (F000:3134, 3259, 327F, 32F5), and the
// run time picks other interrupt-vector templates (D000:14AE). The
// emulator models the 3477-compatible board (bit 7 set via
// Model.Bits20145): the keyboard port at 0x20012 on vector 0Eh and the
// two twinax channels of twinax.go. The second port (Model.AuxPort,
// IOGA.aux) only passes its POST loopback test; nothing is attached.
// regSyncCtl (0x20128) comes from the 3486 mode record (F000:2495-
// 278E). Bits 3-4 are copied to POST state 0x546, and bit 3 there sets
// the polarity POST test 6 expects of the vertical sync bit (F000:3F83-
// 3F95): set for display types 3-5 (3487 HG/HA/HW), clear for the 3486
// and the 3487 HC. So bit 3 is taken as the sync polarity (1 = negative:
// 0x2012F bit 3 reads 0 during the pulse; Model.SyncPolarity).
const regSyncCtl = 0x28

const (
	reg2ndPortData = 0x44
	reg2ndPortCtl  = 0x45
	reg2ndPortAck  = 0x46
)

func newVideo(b *Board) *Video {
	hz := b.Model.FrameHz
	if hz == 0 {
		hz = 60
	}
	v := &Video{b: b, frameCycles: cpuHz / hz}
	// vertical sync lasts about 0.25 ms: 3477 POST test 5 needs it to stay
	// high for only 10-30 polling loops after starting a measurement (the
	// 3486 is shorter, see Model3486)
	v.vsyncCycles = cpuHz / 4000
	if b.Model.VsyncCycles != 0 {
		v.vsyncCycles = b.Model.VsyncCycles
	}
	v.known[statusReg] = true
	return v
}

// POST test 5 (F000:26FA-2D33) checks the video circuitry with a
// video-signal analyser: after drawing each test pattern it starts the
// analyser (0x2012F bit7) and reads a 4-bit signature from 0x2012F bits
// 4-7, comparing it with the expected value at [BP+11h] of its stack
// frame (F000:2A37; 29D1 accepts any nonzero value). The analyser itself
// is not modelled: while test 5 runs, the register returns the signature
// an intact display produces, i.e. the expected one. The test otherwise
// runs exactly as on real hardware, including everything it draws.
//
// The 3486 has the same analyser in its POST test 6 (F000:3AF8-420D,
// "VDO" on failure): F000:3F44 strobes 0x2012F bit 7, times the vertical
// sync pulse and the time between pulses (windows per display type and
// mode at F000:4318) and compares the signature from bits 4-7 with the
// expected value at [BP+1Bh] (F000:3EC8).
type VideoTest struct {
	Seg, Start, End uint16 // the test's code: CS = Seg, Start <= IP < End
	Expect          uint16 // offset of the expected signature from SS:BP
}

// VideoTest3477 is the 3477's POST test 5.
var VideoTest3477 = VideoTest{Seg: 0xF000, Start: 0x26FA, End: 0x2D34, Expect: 0x11}

// analyserSignature returns the analyser reading for the running test 5
// sub-test, or false outside test 5.
func (v *Video) analyserSignature() (uint8, bool) {
	c := v.b.CPU
	t := &v.b.Model.VideoTest
	if t.End == 0 || c.S[cpu.CS] != t.Seg || c.IP < t.Start || c.IP >= t.End {
		return 0, false
	}
	frame := (uint32(c.S[cpu.SS])<<4 + uint32(c.R[cpu.BP]+t.Expect)) & 0xFFFFF
	return v.b.mem[frame] & 0x0F, true
}

// Read returns a register value.
func (v *Video) Read(off uint32) uint8 {
	if off == statusReg {
		// bits 0-1 are the I2C bus lines (i2c.go), bit 3 vertical sync
		r := v.regs[off]&^0x0B | v.b.I2C.Lines() | v.b.Model.MonitorID
		if v.pos >= v.frameCycles-v.vsyncCycles {
			r |= 0x08
		}
		if v.b.Model.SyncPolarity && v.regs[regSyncCtl]&0x08 != 0 {
			r ^= 0x08 // negative sync selected
		}
		if sig, ok := v.analyserSignature(); ok {
			r = r&0x0F | sig<<4
		}
		v.b.trace(mmioBase+0x100+off, false, 0)
		return r
	}
	if v.b.Model.AuxPort {
		aux := &v.b.IO.aux
		switch off {
		case reg2ndPortData:
			return aux.rx
		case reg2ndPortCtl:
			return aux.status()&^0x80 | v.b.Model.Bits20145
		}
	}
	if !v.known[off] {
		v.b.trace(mmioBase+0x100+off, false, 0)
	}
	return v.regs[off]
}

// Write stores a register value.
func (v *Video) Write(off uint32, val uint8) {
	if !v.known[off] {
		v.b.trace(mmioBase+0x100+off, true, val)
	}
	v.regs[off] = val
	if v.b.Model.AuxPort {
		aux := &v.b.IO.aux
		switch off {
		case reg2ndPortData:
			aux.writeData(val)
		case reg2ndPortCtl:
			aux.writeControl(val)
		case reg2ndPortAck:
			aux.ack()
		}
	}
	switch off {
	case statusReg:
		v.b.I2C.Drive(val)
	case regEngineStart:
		v.engineBusy = true
	case regEngineAck:
		v.b.IO.videoIRQ = false
	}
}

// Video range engine (C000:5717): the run time writes a range of video
// RAM in 4-byte units to 0x2013B/3A (end, high/low) and 0x20139/38
// (start, high/low; writing 0x20138 starts it), sets SS:563 bit 1 and
// waits until the video interrupt (vector 0Ch, C000:5702) acknowledges
// with 0x20136 = FF and clears that bit. Before this was modelled the
// run time hung at C000:9D1A after leaving Setup. What the engine does
// to the range is not known (guess: it reformats the cells of the
// 4-byte-per-cell buffer at [1317] for display); only its completion is
// modelled, at the next vertical sync.
const (
	regEngineAck   = 0x36
	regEngineStart = 0x38
)

// Tick advances the raster position by n CPU cycles. Entering vertical
// sync raises the frame timer interrupt (see IOGA.FrameTimer).
func (v *Video) Tick(n int) {
	inSync := v.pos >= v.frameCycles-v.vsyncCycles
	v.pos += n
	for v.pos >= v.frameCycles {
		v.pos -= v.frameCycles
	}
	if v.b.Model.TimerAfterVsync {
		// the frame timer fires as vertical sync ends (wrapping to the
		// next frame)
		if inSync && v.pos < v.frameCycles-v.vsyncCycles {
			v.b.IO.FrameTimer()
		}
	}
	if !inSync && v.pos >= v.frameCycles-v.vsyncCycles {
		if !v.b.Model.TimerAfterVsync {
			v.b.IO.FrameTimer()
		}
		if v.engineBusy {
			v.engineBusy = false
			v.b.IO.videoIRQ = true
		}
	}
}

// Screen geometry, decoded from the CRTC as programmed by the mode-set
// routine F000:15AB (records at F000:16BA-1830, pointer table F000:19D8):
//
//	0x20130 (word)  screen start, offset in video segment 0800 (4200 ->
//	                0xC200)
//	0x20134 (word)  status-row start (6E00 -> 0xEE00)
//	0x20112         character cell height - 1 (13 / 10 / 0B -> 20/17/12)
//	0x20115         displayed rows (18 / 1B / 2B -> 24 / 27 / 43)
//
//	0x20123         displayed columns - 1 (4F / 83 -> 80 / 132)
//
// Each cell is 3 bytes (EBCDIC character, attribute, extra) and rows are
// stored back to back: 240 bytes apart in 80-column modes, 396 in
// 132-column modes. The 27x132 mode (record selected by C000:3511 when
// the session's line length [0x1277] is 0x84) programs 0x20123 = 83,
// 0x20115 = 1B, screen start 4201 and status row 6E01; the 24x80 mode
// 4F, 18, 4200 and 6E00 (TestFirmware27x132, controller package).
const (
	videoSeg    = 0x8000
	cellBytes   = 3
	regStart    = 0x30
	regStatus   = 0x34
	regCellH    = 0x12
	regRows     = 0x15
	regCols     = 0x23
	defaultRows = 24
	defaultCols = 80
)

// Font RAM: two fonts of 256 glyphs, up to 16 pixels wide. Font 1: the
// left half of glyph c, row r is at 0x18000 + c*32 + r and the right half
// 0x2000 higher (bit 7 = leftmost pixel). Font 2 (attribute bit 7) is the
// same at 0x1C000 (e.g. glyph 0C there is a horizontal rule).
const (
	fontBase = 0x18000
	fontSize = 0x8000 // font 1 (left, right) + font 2 (left, right)
)

// Cell width in dots: the horizontal totals of the mode records (104
// characters in 80-column modes, 174 in 132-column modes) give 15-dot
// cells at 80 columns and 9-dot cells at 132 (font 2's rule glyph is
// exactly 15 dots wide).
const (
	cellWidth80  = 15
	cellWidth132 = 9
)

// Cursor registers: 0x20117 column, 0x20118 row, 0x20127 bit 6 = cursor
// on (C000:2360-2381).
const (
	regCursorCol = 0x17
	regCursorRow = 0x18
	regCursorCtl = 0x27
)

// CursorShape returns the cursor's shape from 0x20127 as the 3486
// firmware programs it (Setup display > Cursor: bit 5 = underline, clear
// = block; bit 4 = blink; found by toggling each choice: 60 underline,
// 40 block, 70 blinking underline, 50 blinking block). ok is false for
// models where these bits have not been checked (the 3477).
func (v *Video) CursorShape() (block, blink, ok bool) {
	if v.b.Model.CellFormat != Cells3486 {
		return false, false, false
	}
	c := v.regs[regCursorCtl]
	return c&0x20 == 0, c&0x10 != 0, true
}

// Cursor returns the cursor position and whether it is shown.
func (v *Video) Cursor() (row, col int, on bool) {
	return int(v.regs[regCursorRow]), int(v.regs[regCursorCol]), v.regs[regCursorCtl]&0x40 != 0
}

// CellWidth returns the character cell width in dots for the current
// column count.
func (v *Video) CellWidth(cols int) int {
	m := v.b.Model
	if cols > 80 {
		if m.CellWidth132 != 0 {
			return m.CellWidth132
		}
		return cellWidth132
	}
	if m.CellWidth80 != 0 {
		return m.CellWidth80
	}
	return cellWidth80
}

// Screen returns the current geometry (rows include the status row at
// the bottom), the character cell height in scan lines, and a copy of the
// cells (3 bytes each).
func (v *Video) Screen() (rows, cols, cellHeight int, cells []byte) {
	return v.ScreenTo(nil)
}

// ScreenTo is Screen, reusing buf for the cells when it is large enough
// (the result then aliases buf).
func (v *Video) ScreenTo(buf []byte) (rows, cols, cellHeight int, cells []byte) {
	mem := v.b.Mem()
	word := func(r int) uint32 { return uint32(v.regs[r]) | uint32(v.regs[r+1])<<8 }
	start := videoSeg + word(regStart)
	status := videoSeg + word(regStatus)
	n := int(v.regs[regRows])
	if n == 0 || n > 60 {
		n = defaultRows // CRTC not programmed yet
	}
	cellHeight = int(v.regs[regCellH]) + 1
	if cellHeight < 8 || cellHeight > 32 {
		cellHeight = 20
	}
	cols = defaultCols
	if c := int(v.regs[regCols]) + 1; c == 132 {
		cols = c
	}
	rows = n + 1
	size := rows * cols * cellBytes
	if cap(buf) >= size {
		cells = buf[:size]
		clear(cells)
	} else {
		cells = make([]byte, size)
	}
	row := func(dst int, src uint32) {
		if src+uint32(cols*cellBytes) <= uint32(len(mem)) {
			copy(cells[dst*cols*cellBytes:(dst+1)*cols*cellBytes], mem[src:])
		}
	}
	stride := uint32(cols * cellBytes)
	for r := 0; r < n; r++ {
		row(r, start+uint32(r)*stride)
	}
	row(n, status)
	return rows, cols, cellHeight, cells
}

// Font returns a copy of the character-generator RAM (both fonts).
func (v *Video) Font() []byte {
	f := make([]byte, fontSize)
	copy(f, v.FontRAM())
	return f
}

// FontRAM returns the character-generator RAM itself, without copying:
// valid only until the CPU runs again, and not to be modified (callers
// compare it with a saved copy to see whether the font changed).
func (v *Video) FontRAM() []byte { return v.b.Mem()[fontBase : fontBase+fontSize] }

// Reg16 reads a 16-bit CRTC register pair without side effects (tools).
func (v *Video) Reg16(off uint32) uint16 {
	return uint16(v.regs[off]) | uint16(v.regs[off+1])<<8
}
