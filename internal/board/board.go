// Package board models the IBM InfoWindow logic board around the 8088:
// memory map, ROM loading/verification, and the memory-mapped gate
// arrays. Everything the firmware touches that is not modelled yet is
// recorded, so the hardware can be reverse-engineered iteratively.
package board

import (
	"fmt"
	"io/fs"
	"sort"

	"ibm3486/internal/cpu"
)

// Range is a half-open physical address range [Start, End).
type Range struct{ Start, End uint32 }

// ROMFile is one ROM image and the physical address it is mapped at.
type ROMFile struct {
	Name string
	Base uint32
	Size int
}

// Model describes one terminal model's board.
type Model struct {
	Name string
	ROMs []ROMFile
	RAM  []Range
	// Straps is the value read from the I/O gate array's strap register
	// (0x2000A). Bits 1-3 select the display type (the 3477 POST accepts
	// 4, C or E there, F000:044D); bits 4-5 select special start modes
	// (0 = normal boot, F000:0793).
	Straps uint8
	// NVRAM is the battery-backed part of RAM that keeps the Setup
	// configuration across power cycles (nvram.go); DefaultNVRAM is the
	// image a new terminal starts with (nil = all zero, i.e. no valid
	// configuration).
	NVRAM        Range
	DefaultNVRAM []uint8
	// Setup locates the terminal-mode choice and the station addresses
	// in the setup memory (for the emulator's printer station).
	Setup SetupLayout
	// DefaultEEPROM is the monitor's own adjustment EEPROM (I2C device
	// A0, i2c.go) as it comes from the factory (nil = erased). It lives
	// in the monitor, not on the logic board; EEPROMFile names the file
	// the emulator keeps it in, next to nvram.bin ("" = not kept).
	DefaultEEPROM []uint8
	EEPROMFile    string
	// EEPROMValid is the firmware's own acceptance test of a saved
	// EEPROM image (nil = any image of the right size).
	EEPROMValid func(p []uint8) bool
	// NVVolatile are parts of the NVRAM range the firmware rewrites at
	// every power-on (power-on counter, POST state): a change there alone
	// is not worth saving.
	NVVolatile []Range
	// Bits20145 are read-only bits of the video gate array register
	// 0x20145 (the 3486 ROM's second serial port, see video.go). Bit 7
	// set selects the 3477-compatible board: keyboard on vector 0x0E,
	// two twinax channels.
	Bits20145 uint8
	// AuxPort: the board has the second keyboard-style port at 0x20144-
	// 0x20146 (3486).
	AuxPort bool
	// VideoTest is the POST video test whose signal analyser video.go
	// emulates. FrameHz and VsyncCycles set the display timing the POST
	// video tests measure (0 = 60 Hz and cpuHz/4000, the 3477 values).
	VideoTest   VideoTest
	FrameHz     int
	VsyncCycles int
	// TimerAfterVsync raises the 60 Hz frame timer (vector 06h) when
	// vertical sync ends instead of when it begins. The 3486's sync pulse
	// is short (VsyncCycles), and its run time waits for the rising edge
	// of 0x2012F bit 3 with interrupts enabled (D000:9D35-9D4D) while the
	// timer handler (E000:0096) runs for longer than the pulse: a timer
	// raised at the start of sync made that wait miss every pulse.
	TimerAfterVsync bool
	// MonitorID is ORed into 0x2012F bits 0-1 (the I2C lines, i2c.go):
	// the 3486 ROM reads bit 1 as a monitor ID at POST (F000:09EC,
	// 0A25) to tell display type 1 from 2 and 3 (3487 HG) from 4 (HA).
	// Only display type 6 uses the I2C bus.
	MonitorID uint8
	// Volume7: the speaker volume is 0x20010 bits 0-6, up to 0x48
	// (3486, sound.go); otherwise bits 0-4.
	Volume7 bool
	// SyncPolarity: 0x20128 bit 3 inverts the vertical sync bit
	// 0x2012F bit 3 (video.go regSyncCtl).
	SyncPolarity bool
	// CellWidth80/CellWidth132 are the character cell widths in dots
	// (0 = the 3477's 15 and 9, video.go). CellFormat says how video RAM
	// cells encode attributes (cells.go); Color: the display is colour.
	CellWidth80, CellWidth132 int
	CellFormat                CellFormat
	Color                     bool
	// Verify checks the assembled ROM space (indexed by physical address)
	// with the firmware's own checksum rule.
	Verify func(mem *[1 << 20]uint8) error
}

// SetupLayout gives the addresses of three Setup choices: Display
// Address 1 and Printer Address (value, then a check byte: pair sum EA,
// value&7F <= 6) and Terminal Mode (1 One-Display, 2 Two-Display, 3
// Display-Printer; the 3486 adds 4 Two-Display-Printer, which needs the
// three-channel board).
type SetupLayout struct {
	DisplayAddr, PrinterAddr, Mode uint32
}

// page kinds, at 4 KB granularity
const (
	pgUnmapped = iota
	pgRAM
	pgROM
	pgMMIO
)

// mmioBase is the 4 KB page holding both gate arrays (0x20000-0x201FF).
const mmioBase = 0x20000

// Access is one traced hardware access (unmapped or unmodelled MMIO).
type Access struct {
	Addr  uint32
	Write bool
	CS    uint16
	IP    uint16
}

// Board is a complete machine: CPU, memory and devices.
type Board struct {
	Model  *Model
	CPU    *cpu.CPU
	IO     *IOGA
	Video  *Video
	Twinax *Twinax
	// I2C is the monitor I2C bus on 0x2012F bits 0-1 (i2c.go)
	I2C *I2C

	mem  [1 << 20]uint8
	page [256]uint8

	// Accesses counts unmapped/unmodelled accesses by site
	Accesses map[Access]int
	// LastVal records the last value written per traced address
	LastVal map[uint32]uint8
}

// New builds a board for model m, loading its ROMs from roms (see
// ROMSource for where they usually come from).
func New(m *Model, roms fs.FS) (*Board, error) {
	b := &Board{
		Model:    m,
		Accesses: map[Access]int{},
		LastVal:  map[uint32]uint8{},
	}
	for _, r := range m.ROMs {
		data, err := fs.ReadFile(roms, r.Name)
		if err != nil {
			return nil, fmt.Errorf("%s ROM: %w", m.Name, err)
		}
		if len(data) != r.Size {
			return nil, fmt.Errorf("%s ROM %s: size %d, want %d",
				m.Name, r.Name, len(data), r.Size)
		}
		copy(b.mem[r.Base:], data)
		for a := r.Base; a < r.Base+uint32(r.Size); a += 0x1000 {
			b.page[a>>12] = pgROM
		}
	}
	if m.Verify != nil {
		if err := m.Verify(&b.mem); err != nil {
			return nil, fmt.Errorf("%s ROM check failed: %w", m.Name, err)
		}
	}
	for _, r := range m.RAM {
		for a := r.Start; a < r.End; a += 0x1000 {
			b.page[a>>12] = pgRAM
		}
	}
	b.page[mmioBase>>12] = pgMMIO
	if m.DefaultNVRAM != nil {
		// the default is the start of the range (the rest stays zero)
		if len(m.DefaultNVRAM) > int(m.NVRAM.End-m.NVRAM.Start) {
			return nil, fmt.Errorf("%s default setup larger than its NVRAM", m.Name)
		}
		copy(b.mem[m.NVRAM.Start:m.NVRAM.End], m.DefaultNVRAM)
	}
	b.IO = newIOGA(b)
	b.I2C = newI2C()
	if m.DefaultEEPROM != nil {
		b.I2C.LoadEEPROM(m.DefaultEEPROM)
	}
	b.Video = newVideo(b)
	b.Twinax = newTwinax(b)
	b.CPU = cpu.New(b)
	b.CPU.Intr = b.IO
	return b, nil
}

// trace records an access the board does not model.
func (b *Board) trace(addr uint32, write bool, v uint8) {
	k := Access{Addr: addr, Write: write}
	if b.CPU != nil {
		k.CS, k.IP = b.CPU.S[cpu.CS], b.CPU.IP
	}
	b.Accesses[k]++
	if write {
		b.LastVal[addr] = v
	}
}

// Read8 implements cpu.Bus.
func (b *Board) Read8(a uint32) uint8 {
	switch b.page[a>>12] {
	case pgRAM, pgROM:
		return b.mem[a]
	case pgMMIO:
		return b.mmioRead(a)
	}
	b.trace(a, false, 0)
	return 0xFF
}

// Write8 implements cpu.Bus.
func (b *Board) Write8(a uint32, v uint8) {
	switch b.page[a>>12] {
	case pgRAM:
		b.mem[a] = v
		return
	case pgMMIO:
		b.mmioWrite(a, v)
		return
	}
	b.trace(a, true, v) // ROM or unmapped
}

// In8/Out8: the firmware uses no I/O ports; record any use.
func (b *Board) In8(p uint16) uint8 {
	b.trace(0x100000|uint32(p), false, 0)
	return 0xFF
}

func (b *Board) Out8(p uint16, v uint8) { b.trace(0x100000|uint32(p), true, v) }

func (b *Board) mmioRead(a uint32) uint8 {
	off := a - mmioBase
	if off < 0x100 {
		return b.IO.Read(off)
	}
	if off < 0x200 {
		return b.Video.Read(off - 0x100)
	}
	b.trace(a, false, 0)
	return 0xFF
}

func (b *Board) mmioWrite(a uint32, v uint8) {
	off := a - mmioBase
	switch {
	case off < 0x100:
		b.IO.Write(off, v)
	case off < 0x200:
		b.Video.Write(off-0x100, v)
	default:
		b.trace(a, true, v)
	}
}

// Mem gives direct access to physical memory (for devices and tests).
func (b *Board) Mem() *[1 << 20]uint8 { return &b.mem }

// Run executes until at least `cycles` CPU cycles have elapsed, ticking
// the devices as time passes.
func (b *Board) Run(cycles uint64) {
	end := b.CPU.Cycles + cycles
	for b.CPU.Cycles < end {
		b.Step()
	}
}

// Step executes one instruction, ticks the devices, and returns the
// cycles used.
func (b *Board) Step() int {
	n := b.CPU.Step()
	b.Video.Tick(n)
	b.IO.Tick(n)
	return n
}

// TraceReport lists traced accesses, most frequent first.
func (b *Board) TraceReport(max int) []string {
	type kv struct {
		k Access
		n int
	}
	var all []kv
	for k, n := range b.Accesses {
		all = append(all, kv{k, n})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].n != all[j].n {
			return all[i].n > all[j].n
		}
		return all[i].k.Addr < all[j].k.Addr
	})
	var out []string
	for i, e := range all {
		if i >= max {
			break
		}
		rw := "R"
		if e.k.Write {
			rw = fmt.Sprintf("W(last %02X)", b.LastVal[e.k.Addr])
		}
		out = append(out, fmt.Sprintf("%6d  %05X %-12s at %04X:%04X",
			e.n, e.k.Addr, rw, e.k.CS, e.k.IP))
	}
	return out
}

// PatchROM overwrites one ROM byte. It exists only for the reverse-
// engineering probe (e.g. to step past a failing POST test); the
// emulator itself always runs the ROM unmodified.
func (b *Board) PatchROM(addr uint32, v uint8) { b.mem[addr&0xFFFFF] = v }
