package board

// The 3477's speaker is driven by two gate-array registers (found by
// tracing the firmware):
//
//	0x20010 W  tone control. Bit 7 = tone on, bits 0-4 = volume (the
//	           alarm forces 0x1F, C000:5972), bits 5-6 unknown (cleared
//	           for the alarm, possibly the pitch [G]). The timer interrupt
//	           (60 Hz) switches the tone on for the requested number of
//	           ticks, ss:[0x45] (C000:5938-59CD): 50 for the host alarm,
//	           13 for local error beeps. POST writes 0x9B (a short beep at
//	           power-on) and then 0. The low bits keep the volume of the
//	           Setup's click/alarm choice (ss:[0x382] alarm, ss:[0x383]
//	           click).
//	0x20011 W  key click: the firmware writes 4 after each key
//	           (C000:5D08), with the click volume just written to 0x20010.
const (
	regSound = 0x10
	regClick = 0x11
)

// Sound is the speaker state for the browser.
type Sound struct {
	ToneOn bool   // a tone is sounding
	Volume uint8  // 0-31, of the tone, or of the last click
	Clicks uint32 // key clicks so far (each one is a short tick)
}

// On the 3486 (Model.Volume7) the volume is bits 0-6 and bit 7 the
// tone: the click routine E000:080A writes the volume ss:[0x3D9] & 7F to
// 0x20010, then 4 to 0x20011. Setup input devices > Keyboard Clicker >
// Volume Off, 1, 2, 3, 4, High gives 00, 10, 18, 1F, 3F, 48 (setup byte
// 0x5B9 = 1-6). A click at volume 0 is silent and not counted. Click No
// (0x5B8 = 2) makes the keyboard handler skip the click (E000:BEB9-BEE2,
// gated by ss:[0x3DA] bit 6); the firmware still clicks on its Setup
// screens, as the ROM decides per key ([0x1291] bit 3).
const volume7Max = 0x48

// sound records writes to the speaker registers.
type sound struct {
	ctl     uint8 // last value written to 0x20010
	clicks  uint32
	volume7 bool // Model.Volume7
}

func (s *sound) write(off uint32, v uint8) {
	switch off {
	case regSound:
		s.ctl = v
	case regClick:
		if s.volume7 && s.ctl&0x7F == 0 {
			return // volume Off: no sound
		}
		s.clicks++
	}
}

// volume returns the volume field scaled to 0-31.
func (s *sound) volume() uint8 {
	if !s.volume7 {
		return s.ctl & 0x1F
	}
	v := int(s.ctl&0x7F) * 31 / volume7Max
	return uint8(min(v, 31))
}

// Sound returns the speaker state.
func (g *IOGA) Sound() Sound {
	return Sound{ToneOn: g.snd.ctl&0x80 != 0, Volume: g.snd.volume(), Clicks: g.snd.clicks}
}
