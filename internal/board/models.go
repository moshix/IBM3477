package board

import (
	"errors"
	"fmt"
)

// wordSum is the firmware's ROM check: the 16-bit little-endian word sum
// of a memory range.
func wordSum(mem *[1 << 20]uint8, start, end uint32) uint16 {
	var s uint16
	for a := start; a < end; a += 2 {
		s += uint16(mem[a]) | uint16(mem[a+1])<<8
	}
	return s
}

// Model3477 is the IBM 3477 InfoWindow: two 128K ROMs at C0000-FFFFF
// (part2 below part1) and 128K of RAM at 0-1FFFF (POST test 1, table
// F000:1C24, checks 0000:0000, 0000:0B00, 0000:8000 and 1000:0000).
var Model3477 = Model{
	Name: "3477",
	ROMs: []ROMFile{
		{Name: "ibm3477_part2.bin", Base: 0xC0000, Size: 0x20000},
		{Name: "ibm3477_part1.bin", Base: 0xE0000, Size: 0x20000},
	},
	RAM:       []Range{{0x00000, 0x20000}},
	Straps:    0x04,
	VideoTest: VideoTest3477,
	// Setup configuration, POST error log and power-on counter
	NVRAM:        Range{0x001A0, 0x00AA0},
	DefaultNVRAM: Default3477Setup,
	Setup:        SetupLayout{DisplayAddr: 0x1A0, PrinterAddr: 0x1A4, Mode: 0x1A6},
	// power-on counter (F000:01D1-01EB)
	NVVolatile: []Range{{0x00A90, 0x00A94}},
	// Each 64K segment of the 3477 ROM is padded to a fixed word sum
	Verify: func(mem *[1 << 20]uint8) error {
		want := []uint16{0x1234, 0x5678, 0x9ABC, 0xDEF0}
		for i, w := range want {
			base := 0xC0000 + uint32(i)*0x10000
			if got := wordSum(mem, base, base+0x10000); got != w {
				return fmt.Errorf("segment %04X word sum %04X, want %04X",
					base>>4, got, w)
			}
		}
		return nil
	},
}

// Default3477Setup is the start of the 3477's non-volatile RAM (physical
// 0x1A0-0x1FF) as the firmware's own Setup writes it (captured by driving
// the Setup screens in the emulator, see the NVRAM notes). The rest of
// the range starts out zero. Choices are stored as index+1 (FF = none):
//
//	1A0/1A1 Display Address 1 = 0, check byte (pair sum must be EA)
//	1A2/1A3 Display Address 2 = 0, check byte
//	1A4/1A5 Printer Address   = 0, check byte
//	1A6     Terminal Mode     = One-Display
//	1A7/1A8 Display Address 1/2 = 0 (index form)
//	1A9     Character Set     = Country Specific
//	1AA     Printer Address   = 0
//	1AB     Printer character set = PC
//	1AD     Printer Emulation = 5256
//	1B6-1BE serial number in index form (0-9A-Z -> 1..36)
//	1A6-1DD all other choices: IBM defaults
//	1DE     check byte: sum(1A6-1DD) + 1DE = EA (POST test 7, F000:14B2)
//	1F6-1FE machine serial number "78-1234567" in EBCDIC
//	1FF     check byte: sum(1F6-1FE) + 1FF = EA (F000:147E)
var Default3477Setup = []uint8{
	0x00, 0xEA, 0x00, 0xEA, 0x00, 0xEA, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0xFF, 0x01, 0x01, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x08, 0x09, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x04,
	0x01, 0x04, 0x01, 0x02, 0x01, 0x01, 0x02, 0x01, 0x01, 0x02, 0x01, 0xFF, 0x02, 0x03, 0x04, 0xFF,
	0x01, 0x01, 0x01, 0x01, 0x02, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x20, 0x6C, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xF7, 0xF8, 0xF1, 0xF2, 0xF3, 0xF4, 0xF5, 0xF6, 0xF7, 0x4F,
}

// Model3486 is the IBM 3486/3487 InfoWindow II: one 512K ROM at
// 80000-FFFFF whose word sum must be 0x619A (POST F000:0285-02BD sums
// the stored per-segment sums; table F000:2B97). The same firmware drives
// the 3486 and the 3487 (and brands itself 3476/3477 on other boards:
// model tables at F000:FF40 and F000:FF80); the straps pick the display
// type and with it the identity, e.g. the power-on logo "3486 Control
// Program" or "3487 Control Program" (texts at A4626/A463B).
//
// Hardware differences from the 3477 that matter to the emulator:
//
//   - Straps 0x2000A (F000:09CE-0AF2): bits 1-3 select the display type
//     0x504: 2 = 3486 BA (type 1 or 2 by monitor ID 0x2012F bit 1), A =
//     3487 HG/HA (3/4, by the monitor ID), 8 = HW (5), C = HC colour (6,
//     monitor on the I2C bus), 4 = type 7 (POST fails); 6 and 0 are
//     rejected (0x505 = FF: POST stops in the blink loop F000:0AFF).
//     Model suffixes per type at F000:FF4C: BA0 BA0 HG0 HA0 HW0 HC0 XXX.
//     Bit 6 clear means a 3487 feature card is fitted (F000:0F6D); POST
//     test 3 then wants its ID 3487 at 6000:0000 ("EXP" error
//     otherwise).
//   - 0x20145 bit 7 selects the 3477-compatible board (Bits20145).
//   - the second keyboard-style port at 0x20144 (AuxPort).
//   - the POST video test and its vertical sync timing (VideoTest,
//     VsyncCycles, TimerAfterVsync, SyncPolarity).
//
// Model3486 is the 3487 model HC (colour), the identity the "3486"
// model shows by default; MonitorModel gives the monochrome 3487 HG and
// the original 3486 BA.
var Model3486 = model3486Variant(MonitorColor)

// Monitor choices of the 3486 model (MonitorModel).
const (
	// MonitorColor: IBM 3487 model HC, colour, straps 0x4C (display type
	// 6). The firmware keeps a colour per cell (Cells3486), offers Color
	// Mapping in Setup display, and shows 24x80 and 27x132; font cells
	// are 12 dots wide at 80 columns and 8 at 132 (rule glyph), 21 and 18
	// lines high. Logo "3487 Control Program".
	MonitorColor = "color"
	// MonitorMono: IBM 3487 model HG, monochrome green, straps 0x4A with
	// monitor ID bit 1 set (display type 3). 24x80 and 27x132. Logo "3487
	// Control Program".
	MonitorMono = "mono"
	// Monitor3486: the original IBM 3486 model BA, monochrome, straps
	// 0x42 (display type 2). 24x80 only: the station keeps 24x80 when
	// sent 27x132 (TestFirmware3486Wide), and POST test 6 times only
	// mode 2 (24x80) for display types 1/2 (F000:4226). Font cells 9
	// dots wide, 16 lines high. Logo "3486 Control Program".
	Monitor3486 = "3486"
)

// MonitorModel returns model name with the given monitor ("" = the
// model's own). Only the 3486 has monitor choices.
func MonitorModel(name, monitor string) (*Model, error) {
	m, ok := Models[name]
	if !ok {
		return nil, fmt.Errorf("unknown model %q", name)
	}
	if monitor == "" {
		return m, nil
	}
	if name == "3486" {
		switch monitor {
		case MonitorColor:
			return &Model3486, nil
		case MonitorMono:
			return &Model3486Mono, nil
		case Monitor3486:
			return &Model3486BA, nil
		}
	}
	return nil, fmt.Errorf("model %s has no monitor %q", name, monitor)
}

// Model3486Mono and Model3486BA are the other monitors of the 3486 model.
var (
	Model3486Mono = model3486Variant(MonitorMono)
	Model3486BA   = model3486Variant(Monitor3486)
)

// model3486Variant builds the 3486 model for one monitor.
func model3486Variant(monitor string) Model {
	m := model3486Base
	switch monitor {
	case MonitorColor:
		m.Straps = 0x4C
		m.Color = true
		m.CellWidth80, m.CellWidth132 = 12, 8
		m.DefaultNVRAM = Default3487Setup
		m.DefaultEEPROM = Default3487HCEEPROM
		m.EEPROMFile = "monitor-3487hc.bin"
		m.EEPROMValid = ValidEEPROM3487HC
	case MonitorMono:
		m.Straps, m.MonitorID = 0x4A, 0x02
		m.CellWidth80, m.CellWidth132 = 12, 8
		m.DefaultNVRAM = Default3487HGSetup
	case Monitor3486:
		m.Straps = 0x42
		m.CellWidth80 = 9
		m.DefaultNVRAM = Default3486Setup
	}
	return m
}

// model3486Base is what all 3486 monitors share.
var model3486Base = Model{
	Name: "3486",
	ROMs: []ROMFile{{Name: "IBM3486.bin", Base: 0x80000, Size: 0x80000}},
	// POST's RAM test (table F000:2EBC, loop F000:2D3F) covers 0-27F,
	// D80-1FFFF, 38000-39E7F, 3C080-3F07F and 43084-469DF
	RAM: []Range{
		{0x00000, 0x20000},
		{0x38000, 0x50000},
	},
	// 0x280-0xD7F is the one low-RAM range the RAM test skips: Setup
	// configuration, serial number, ROM sums and power-on counter (see
	// Default3486Setup). 0x500-0x55F inside it is POST's own state,
	// rewritten at every power-on (F000:2A7C).
	NVRAM:      Range{0x00280, 0x00D80},
	NVVolatile: []Range{{0x002F4, 0x002F8}, {0x00500, 0x00560}},
	// Terminal Mode 3 (Display-Printer) puts the printer address on
	// twinax channel 1 (0x20008 bits 3-5), mode 2 Display Address 2
	Setup:     SetupLayout{DisplayAddr: 0x560, PrinterAddr: 0x564, Mode: 0x566},
	Bits20145: 0x80,
	AuxPort:   true,
	VideoTest: VideoTest{Seg: 0xF000, Start: 0x3AF8, End: 0x420E, Expect: 0x1B},
	// POST test 6 requires the vertical sync pulse to last 3-9 of its
	// polling loops (F000:3FFD, window [BP+14h]/[BP+16h] = 7/10 from
	// F000:4318); in the emulator that is about 550-1300 cycles
	VsyncCycles:     850,
	TimerAfterVsync: true,
	SyncPolarity:    true,
	Volume7:         true,
	CellFormat:      Cells3486,
	Verify: func(mem *[1 << 20]uint8) error {
		if got := wordSum(mem, 0x80000, 0x100000); got != 0x619A {
			return fmt.Errorf("word sum of 80000-FFFFF is %04X, want 619A: "+
				"%w", got, ErrPartial3486)
		}
		return nil
	},
}

// Default3486Setup is the 3486's non-volatile RAM (0x280-0xD7F) as its
// own Setup writes it, captured by driving the Setup screens in the
// emulator from all-zero RAM: Customize workstation with One-Display,
// Display Address 1 = 0 (everything else the IBM defaults), F3; Update
// serial number 78-1234567, F3; F3 = Exit. The POST state (0x500-0x55F)
// and the power-on counter are zero. Layout (choices stored as index+1,
// FF = none, as on the 3477):
//
//	280/281 ABCD: marker of POST's non-destructive RAM test (F000:02C2-
//	        032B restores the word at [282]:[284]... if it is missing)
//	2F4     32-bit power-on counter (F000:0587-05A1)
//	4E2-4F3 per-64K-segment ROM word sums, total 619A (F000:0285)
//	560/561 Display Address 1 = 0, check byte (pair sum EA, value&7F <= 6)
//	562/563 Display Address 2 = none (FF EB), 564/565 Printer Address
//	566     Terminal Mode (1 = One-Display)
//	566-5FF other Customization and Online Setup choices
//	600     check byte: sum(566-5FF) + 600 = EA (F000:4500, DF92-DFC1)
//	648-650 serial number "78-1234567" in EBCDIC, 651 check byte (EA)
//	D00-D7E another check-summed block (all zero), D7F check byte
//	        (F000:4524, DFCA)
//
// POST test 8 (F000:44F8) flags a bad sum or address pair in 0x500/0x501
// and the run time then opens Offline Setup with "Selections have been
// reset to the IBM default values."
var Default3486Setup = func() []uint8 {
	img := make([]uint8, 0xD80-0x280)
	put := func(addr uint32, b ...uint8) { copy(img[addr-0x280:], b) }
	put(0x280, 0xCD, 0xAB, 0x1E, 0x96)
	put(0x4E2, 0x78, 0x78, 0x42, 0x13, 0x42, 0x13, 0x77, 0x77, 0x78, 0x78,
		0x42, 0x13, 0x42, 0x13, 0x77, 0x77, 0xB4, 0x34,
		0xF0, 0xF0, 0xF0, 0xF0, 0xF0, 0xF0, 0xF0, 0xF0, 0xF0, 0xF0, 0xF0)
	put(0x560,
		0x00, 0xEA, 0xFF, 0xEB, 0xFF, 0xEB, 0x01, 0xFF, 0x01, 0xFF, 0xFF, 0x01, 0xFF, 0xFF, 0xFF, 0xFF,
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x01, 0x02, 0x01, 0x01, 0x01, 0x01, 0x01, 0xFF,
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
		0xFF, 0xFF, 0xFF, 0x08, 0x09, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x04, 0x01, 0x02, 0x01,
		0x01, 0x02, 0x01, 0x01, 0x02, 0x01, 0xFF, 0x01, 0x01, 0x02, 0x01, 0xFF, 0x02, 0xFF, 0x03, 0xFF,
		0x04, 0xFF, 0xFF, 0x01, 0xFF, 0x02, 0xFF, 0x03, 0x01, 0x04, 0x01, 0x02, 0x03, 0x03, 0x02, 0x01,
		0x01, 0xFF, 0x03, 0x04, 0xFF, 0x01, 0x01, 0x01, 0x01, 0x02, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
		0x02, 0x01, 0x01, 0xFF, 0x01, 0x01, 0xFF, 0x01, 0x01, 0xFF, 0x01, 0x01, 0x02)
	put(0x5EE, 0x02, 0x03, 0x0E, 0x42, 0x3F, 0x78, 0x3C, 0x01, 0x0C, 0x10,
		0x15, 0x18, 0x28, 0x42, 0x01, 0x01, 0x00, 0x00, 0x86)
	put(0x648, 0xF7, 0xF8, 0xF1, 0xF2, 0xF3, 0xF4, 0xF5, 0xF6, 0xF7, 0x4F)
	// 24 entries FFFF 0000 at 660-6BF (meaning unknown)
	for a := uint32(0x660); a < 0x6C0; a += 4 {
		put(a, 0xFF, 0xFF)
	}
	put(0xD7F, 0xEA)
	return img
}()

// Default3487HCEEPROM is the colour monitor's adjustment EEPROM (I2C
// device A0, 24C02-style) as a factory-aligned 3487 HC monitor holds it.
//
// POST test 1 (F000:45FE) checks this EEPROM, but only for display type
// 6 and only once the power-on counter 0x2F4 is non-zero (F000:461F-
// 463F): the very first power-on of a new terminal skips it. On later
// power-ons it compares eight bytes with its defaults (F000:4993,
// ValidEEPROM3487HC; if they differ, it rewrites the defaults, up to 7
// times, F000:4659-4688) and then byte
// 0x30, the front-of-screen alignment flag: AA = the monitor was aligned
// at the factory, 55 = not aligned (F000:46A5-46D5). A 55 there, or a
// restored EEPROM, makes POST fail with "FOS" (F000:47C0-483B: 0x51E bit
// 7, status-row letter "D") and stop. An erased EEPROM (what the
// emulator had before this was modelled, on every power-on) thus booted
// once, with the counter at 0, and then never again.
//
// The image is what the firmware itself writes when it restores the
// EEPROM (captured in the emulator), with 0x30 = AA as after the factory
// alignment. When POST test 1 runs it copies EEPROM bytes 0x2B-0x2D to
// the setup memory at 0x2FC-0x2FE (F000:4716-476C) and bytes 0x1B, 0x29
// and 0x2A (offsets from the table at F000:4C1C) to 0x2F8-0x2FA
// (F000:4770-47A6).
var Default3487HCEEPROM = []uint8{
	0xAA, 0x03, 0x10, 0x40, 0x00, 0x3A, 0x0F, 0x18, 0x3A, 0x3F, 0x34, 0x17, 0x30, 0x40, 0x00, 0x24,
	0x18, 0x26, 0x32, 0x32, 0x32, 0x15, 0x32, 0x8C, 0x00, 0x28, 0x30, 0x16, 0x03, 0x04, 0x21, 0x07,
	0x20, 0x06, 0x00, 0x20, 0x10, 0x00, 0x00, 0x00, 0x00, 0x20, 0x16, 0x00, 0x00, 0x00, 0x00, 0x00,
	0xAA, 0x20, 0x16, 0x20, 0x21, 0x30, 0x06, 0x32,
}

// ValidEEPROM3487HC reports whether p is a 3487 HC monitor EEPROM that
// POST test 1 accepts as it is: the full size, the eight bytes F000:4993
// compares with its defaults (00 = AA, 01 = 03, 03 = 40, 04 = 00, 0D =
// 40, 0E = 00, 17 = 8C, 18 = 00; offsets at F000:4BCC, values from the
// table at F000:4BD4; a mismatch makes it rewrite the defaults), and the
// front-of-screen alignment flag 0x30 = AA (F000:46A5; anything else
// stops POST with "FOS"). This is the firmware's whole validity check:
// there is no checksum over the other bytes.
func ValidEEPROM3487HC(p []uint8) bool {
	if len(p) != EEPROMSize {
		return false
	}
	for _, c := range [...][2]uint8{{0x00, 0xAA}, {0x01, 0x03}, {0x03, 0x40}, {0x04, 0x00},
		{0x0D, 0x40}, {0x0E, 0x00}, {0x17, 0x8C}, {0x18, 0x00}, {0x30, 0xAA}} {
		if p[c[0]] != c[1] {
			return false
		}
	}
	return true
}

// Default3487Setup is the 3487 HC's non-volatile RAM (MonitorColor),
// captured like Default3486Setup with the same keystrokes: its own IBM
// defaults differ in five Setup choices (rule line colour, ...) and so in
// the check byte at 0x600. Default3487HGSetup is the same for the 3487 HG
// (MonitorMono). Both then got Setup display > Cursor Style = Block and
// Blink = Yes through the firmware's Online Setup (0x59D 1 -> 2, 0x59E 2
// -> 1; the check byte 0x600 stays, as the firmware wrote it): the
// cursor register 0x20127 then reads 50 (video.go CursorShape).
var Default3487Setup = func() []uint8 {
	img := append([]uint8(nil), Default3486Setup...)
	for _, p := range [][2]uint32{{0x5A1, 0x01}, {0x5A7, 0x03}, {0x5A8, 0x02},
		{0x5C9, 0x01}, {0x5EE, 0x03}, {0x600, 0x84}, {0x59D, 0x02}, {0x59E, 0x01}} {
		img[p[0]-0x280] = uint8(p[1])
	}
	return img
}()

var Default3487HGSetup = func() []uint8 {
	img := append([]uint8(nil), Default3486Setup...)
	for _, p := range [][2]uint32{{0x5A7, 0x04}, {0x5A8, 0x02}, {0x600, 0x82},
		{0x59D, 0x02}, {0x59E, 0x01}} {
		img[p[0]-0x280] = uint8(p[1])
	}
	return img
}()

// ErrPartial3486 explains how to fix a 3486 dump that fails its check.
var ErrPartial3486 = errors.New("the 3486 ROM dump is incomplete; " +
	"re-read the chip so that chip A17 is driven (the known bad dump had " +
	"A17 stuck high and contains only segments A000/B000/E000/F000)")

// Models lists the supported models by name.
var Models = map[string]*Model{
	"3477": &Model3477,
	"3486": &Model3486,
}
