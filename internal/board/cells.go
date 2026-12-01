package board

// CellFormat is how a model's firmware encodes the attribute of a screen
// cell in video RAM (3 bytes per cell: character, attribute, extra).
type CellFormat uint8

const (
	// Cells3477: attribute byte = the 5250 field attribute's low 5 bits
	// (0x20-0x3F without bit 5; the firmware's own screens keep bit 5),
	// bit 7 = symbol font in the status row; extra bit 7 = non-display
	// field. The browser and Snapshot use this format.
	Cells3477 CellFormat = iota
	// Cells3486: the 3486/3487 firmware. Found by sending every 5250
	// attribute 0x20-0x3F from the workstation controller and reading
	// video RAM (TestFirmware3486Attributes):
	//
	//	attribute byte, monochrome display (3486, display type 1/2):
	//	  low 5 bits as 5250 (01 reverse, 02 high intensity, 04
	//	  underline, 08 with 02 = blink, 10 column separator), but a
	//	  non-display field (x7/xF) is 20 (30 with column separator)
	//	attribute byte, colour display (3487 HC, display type 6):
	//	  01 reverse, 04 underline, 08 blink, 10 column separator, 20
	//	  non-display; the colour is in the extra byte
	//	attribute byte, both: 80 = symbol font (status row; there bit 0
	//	  is the separator line, as on the 3477)
	//	extra byte, colour display: colour, bit 3 red, bit 2 green, bit
	//	  1 blue: 04 green, 0E white, 08 red, 06 turquoise, 0C yellow,
	//	  0A pink, 02 blue (5250 20, 22, 28, 30, 32, 38, 3A). The Setup
	//	  screens use the same codes (title blue, choices green, selected
	//	  white).
	//	extra byte, monochrome display: 04 on cells outside host fields
	//	  and on Setup screens, 00 in host fields; no visible meaning
	//	  found (it is the colour code "green").
	Cells3486
)

// Colour indexes of Snapshot colours (the order of the 5250 colours).
const (
	ColorGreen = iota
	ColorWhite
	ColorRed
	ColorTurquoise
	ColorYellow
	ColorPink
	ColorBlue
	// ColorNone: no colour (monochrome, or a code the table lacks)
	ColorNone = 0xFF
)

// colorIndex maps a 3486-format extra byte (colour display) to a colour
// index; bit 0 is not used by any 5250 colour.
var colorIndex = [8]uint8{
	ColorNone, ColorBlue, ColorGreen, ColorTurquoise,
	ColorRed, ColorPink, ColorYellow, ColorWhite,
}

// colorAttr is the 5250 attribute (low 5 bits) of each colour index:
// green 20, white 22, red 28, turquoise 30, yellow 32, pink 38, blue 3A,
// but without the column-separator bit 10 of turquoise and yellow: the
// firmware keeps that bit in the raw attribute (host fields 30-36 have
// it, its own Setup screens draw yellow and turquoise without it), so
// Normalize takes it from there. ColorNone (no colour code) counts as
// green.
var colorAttr = func() (t [256]uint8) {
	for i, a := range [7]uint8{0x00, 0x02, 0x08, 0x00, 0x02, 0x18, 0x1A} {
		t[i] = a
	}
	return t
}()

// Normalize rewrites cells (as returned by Screen, cols per row, the
// status row last) into the Cells3477 format in place, so that one
// renderer serves every model, and returns the colour index of each cell
// (appended to colors[:0]) for a colour display, nil otherwise.
//
// For a 3486 colour display the attribute byte becomes the 5250
// attribute again (its low 5 bits, as on the 3477): the colour's bits (22
// white, 28 red, ...) plus reverse 01 and underline 04, so a monochrome
// rendering shows white and yellow bright, as a 5250 mono display does,
// and Setup's selected choices (drawn white) stand out. The colours
// themselves are in the returned slice.
func (v *Video) Normalize(cells []byte, cols int, colors []byte) []byte {
	m := v.b.Model
	if m.CellFormat != Cells3486 || cols == 0 {
		return nil
	}
	n := len(cells) / 3
	status := n - cols // first cell of the status row
	if m.Color {
		colors = colors[:0]
	}
	for i := 0; i < n; i++ {
		a, x := cells[3*i+1], cells[3*i+2]
		if m.Color {
			colors = append(colors, colorIndex[x>>1&7])
		}
		if i >= status {
			cells[3*i+2] = 0 // status row: attribute bits as on the 3477
			continue
		}
		var extra uint8
		if a&0x20 != 0 {
			extra = cellNonDisplay
		}
		a &^= 0x20
		if m.Color {
			// rebuild the 5250 attribute from the colour, reverse and
			// underline; blink exists in 5250 only for red (2A)
			b := colorAttr[colorIndex[x>>1&7]] | a&0x95
			if a&0x08 != 0 && b&0x1A == 0x08 {
				b |= 0x02
			}
			a = b
		}
		cells[3*i+1], cells[3*i+2] = a, extra
	}
	if !m.Color {
		return nil
	}
	return colors
}

// cellNonDisplay is the Cells3477 extra-byte bit of a non-display field.
const cellNonDisplay = 0x80

// Palette is the RGB colour of each colour index, for a colour display.
var Palette = [7][3]uint8{
	ColorGreen:     {0x2A, 0xC8, 0x55},
	ColorWhite:     {0xE8, 0xE8, 0xE8},
	ColorRed:       {0xF0, 0x40, 0x40},
	ColorTurquoise: {0x40, 0xD8, 0xD8},
	ColorYellow:    {0xF0, 0xF0, 0x50},
	ColorPink:      {0xF0, 0x70, 0xD0},
	ColorBlue:      {0x60, 0x80, 0xFF},
}
