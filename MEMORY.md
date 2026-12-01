# Memory map of the IBM 3477 / 3486 InfoWindow terminals

All RAM, ROM and memory-mapped hardware addresses found so far, and what
they contain. This comes from the ROM disassembly (`tools/disasm3486.py`)
and from running the firmware in the emulator (`cmd/probe`).

- **Confidence:** **confirmed** = seen in code and/or observed in the
  emulator; **likely** = strong evidence from the code; **guess** =
  plausible, not verified.
- **Address format:** physical addresses are 5 hex digits (`0x0AA0`).
  ROM code addresses are `segment:offset`.
- **3486 addresses:** they refer to the complete dump `IBM3486.bin`
  (segments 8000–F000).

See also [INTERRUPTS.md](INTERRUPTS.md) for the interrupt system.

---

## IBM 3477

### Overview

| Range | Size | What | Conf. |
|---|---|---|---|
| `0x00000`–`0x1FFFF` | 128K | RAM (POST test 1 checks all of it) | confirmed |
| `0x20000`–`0x200FF` | — | I/O gate array registers | confirmed |
| `0x20100`–`0x201FF` | — | Video gate array (CRTC) registers | confirmed |
| `0xC0000`–`0xDFFFF` | 128K | ROM `ibm3477_part2.bin` (segments C000, D000) | confirmed |
| `0xE0000`–`0xFFFFF` | 128K | ROM `ibm3477_part1.bin` (segments E000, F000) | confirmed |
| everything else | — | unmapped; reads return `FF` in the emulator | — |

POST probes two addresses outside this map to detect options: `0xBFFFC`
(`BFFF:000C`) and `0x45678` (`4567:0008`). See below.

### RAM in detail

POST test 1 (`F000:1C1C`) tests RAM in four pieces, from the table at
`F000:1C24`: `0000:0000` (`0xD0` words), `0000:0B00` (`0x3500` words),
`0000:8000` (`0x4000` words) and `1000:0000` (`0x8000` words). The
earliest code (`F000:1A34`) tests `0x0AA0`–`0x0AFF` and `0x7500`–`0x7FFF`
before a stack exists.

| Address | Contents | Conf. |
|---|---|---|
| `0x00000`–`0x0005F` | Interrupt vector table, vectors `00h`–`17h`. Keyboard = `0Eh` at `0x0038` | confirmed |
| `0x00060`–`0x0007F` | Twinax command class table: class = `table[cmd & 1F] >> 6` (installed from `C000:7993` by `C000:74A2`) | likely |
| `0x00080`–`0x000FF` | Twinax channel 0 microprograms: 4 × 32 bytes, one per command class (copied from `C000:7930`/`7951`/`78EE`/`790F`/`7972` by `C000:7424`); `0x84` = end / disabled | likely |
| `0x00100`–`0x0017F` | Twinax channel 1 microprograms | likely |
| `0x00180`–`0x0018F` | Twinax channel 0 control block: `+0/+1` data DMA address, `+2/+3` count, `+4` mode (1 receive, 2 transmit), `+5` receive count, `+6/+7` receive pointer (advanced by the hardware), `+8` station address, `+B` polled flag, `+C` poll status (`0E` = power on), `+D` scan code for the next poll response (see TWINAX.md) | likely |
| `0x00190`–`0x0019F` | Twinax channel 1 control block (same layout) | likely |
| `0x001A0`–`0x00A9F` | **Non-volatile setup memory** (battery-backed RAM; POST never destroys it). `0x1A0`–`0x1FF` is the configuration: check-summed choices at `0x1A6`–`0x1DE`, display/printer address pairs at `0x1A0`–`0x1A5`, serial number in EBCDIC at `0x1F6`–`0x1FF`. Also holds the POST error log and a power-on counter at `0xA90`. Saved by the emulator in `~/.config/ibm3477/nvram.bin`. See NVRAM.md | confirmed |
| `0x00A20`– | POST error log `00A2:0000` (`F000:087C`): `+4` bit set per display type (`F000:04DA`); `+6` entry index, `1`–`0x15`, wrapping; entries of 3 bytes at `+4+3n` (word and byte) | likely |
| `0x00AA0`–`0x00AFF` | POST state `00AA:0000` (`F000:0880`); see the table below | confirmed |
| `0x05D00`–`0x07FFF` | Main data and stack segment `05D0`: `DS=SS=05D0`, `SP=1700` at reset, `2300` later (stack top `0x8000`). Holds `SS:05A4`/`05A5`/`05A8` (display state) | confirmed |
| `0x07500`–`0x07FFF` | Part of the above, tested at reset before the stack is used | confirmed |
| `0x08000`–`0x17FFF` | Video RAM, segment `0800` | confirmed |
| `0x0C200`–`0x0EE4F` | Screen cells, 3 bytes each: EBCDIC character, attribute (`0x20` = normal), extra byte. After POST: 3695 cells of `40 20 xx` (27×132 + one 131/132-cell status row). Two non-blank bytes at `0xEE36`/`0xEE37` (`D3 62`) are in the status row | confirmed (layout), likely (meaning) |
| `0x18000`–`0x19FFF` | Character generator, font 1, **left halves**: glyph for code *c* at `0x18000 + c·32`, one byte per pixel row (bit 7 = leftmost), up to 32 rows. Indexed by EBCDIC (`C1` = A) | confirmed |
| `0x1A000`–`0x1BFFF` | Font 1 **right halves** (`+0x2000`). Glyphs are 16 pixels wide | confirmed |
| `0x1C000`–`0x1FFFF` | Second font (alternate set or 132-column font), same layout | likely |

The font is built in RAM by the firmware; there is no character-generator
ROM in either dump.

#### POST state block, `0x0AA0` (`00AA:0000`)

| Offset | Contents | Conf. |
|---|---|---|
| `+01` | Display type from the straps: 3, 4 or 5 (`F000:044D`) | confirmed |
| `+02` | Flags. Bit 7 is set when `0xBFFFC` holds `EAEA` or RAM answers at `0x45678` (`F000:0830`–`086B`) | confirmed |
| `+04` | Initialised to `BF` (`F000:0144`) | confirmed |
| `+05` | Start mode from straps bits 4–5: 0 = normal, 2/3/4 = special modes (`F000:0793`). Selects the POST script | confirmed |
| `+16` | Step index into the POST script | confirmed |
| `+17` | Current POST test number (1–9) | confirmed |
| `+18` | Word: pointer to the POST script, from the table at `F000:0253` indexed by `+05` | confirmed |
| `+1A`/`+1B` | Error counter (`F000:0609`) | likely |
| `+1C` | Bit 7 = "keyboard interrupt happened" (set by `F000:08F1`) | confirmed |
| `+23` | 1 = known display type, `FF` = unknown | confirmed |
| `+24` | Initialised to 1 | confirmed |
| `+0A`–`+14` | Twinax test result: `+06` bit 0 = failed; `+0A`, `+0C`, `+0E` = failure details; `+14` = failing station (1 or 2) (`F000:216C`) | likely |

### Memory-mapped hardware, `0x20000`–`0x201FF`

**I/O gate array:**

| Address | Read | Write | Conf. |
|---|---|---|---|
| `0x20000`/`0x20001` | 0 | twinax channel 0/1 start: `80` = (re)start | likely |
| `0x20002`/`0x20003` | interrupt status: ch0 bits 0–6, ch1 bits 8–14, timer bit 15 | write 1 to clear | confirmed |
| `0x20004`/`0x20005` | mask | interrupt mask word, 1 = enabled; `807F` (one session) / `FF7F` (two) at run time | confirmed |
| `0x20007` | — | interrupt enables; bit 0 = keyboard | confirmed |
| `0x20008` | — | twinax station addresses: ch0 bits 0–2, ch1 bits 3–5 (`C000:74B7`) | confirmed |
| `0x20009` | — | twinax control: bit 7 = start strobe, bits 1/2 = station select; 0 at reset, `80` after the twinax test | likely |
| `0x2000A` | straps: bits 1–3 = display type (4/C/E valid), bits 4–5 = start mode | — | confirmed |
| `0x20010` | LED/error code | `9B` at reset and on POST error, 0 = POST passed | confirmed |
| `0x20012` | keyboard byte received | keyboard byte to send | confirmed |
| `0x20013` | status: bit 0 = parity, bit 1 = busy/pending, bit 2 = received | 2 = release line, 3 = inhibit | confirmed |
| `0x20014` | — | keyboard acknowledge (`FF`) | confirmed |
| `0x20015` | — | 0 at reset. Twinax test writes `48`/`44` (test mode or wrap select). On the 3486 bit 1 = beeper | likely |
| `0x20020`–`0x2002B` | `0x2002B` bit `20` (3486) | twinax wrap test: `0x20024` word, `0x20026` word, `0x20028` byte (`F000:2660`) | likely |

**Video gate array (CRTC):**

| Address | Read | Write | Conf. |
|---|---|---|---|
| `0x20127` | — | 0 at reset (`F000:0088`) | — |
| `0x20128` | — | `D0` (`F000:1DBE`) | — |
| `0x20129` | — | `F0` at reset (`F000:0083`) | — |
| `0x2012F` | status: bit 3 = vertical sync; bits 0–1 = monitor ID (`F000:07A2`) | `18` at reset | confirmed (bit 3) |

### ROM in detail

| Address | Contents | Conf. |
|---|---|---|
| `F000:FFF0` | Reset vector: `JMP F000:0000` | confirmed |
| `F000:0000` | `JMP F000:0054`: CLI, gate array init, `SS=05D0`, then `JMP F000:1A32` | confirmed |
| `F000:0002`–`F000:0037` | POST test table, 6-byte entries (flag, flag, far pointer). Table below | confirmed |
| `F000:0054` | Reset entry | confirmed |
| `F000:009C` | Main init after the RAM and ROM checks: straps, display type, start-mode dispatch | confirmed |
| `F000:0173`–`019E` | POST script interpreter: high nibble of each script byte = handler (table at `F000:0257`), low nibble = argument | confirmed |
| `F000:0253` | Table of POST script pointers, indexed by start mode | confirmed |
| `F000:0279` | POST test loop | confirmed |
| `F000:03BA`–`03E5` | POST failure handling: LED `9B` if flag bit `80`, `HLT` unless flag bit `40` | confirmed |
| `F000:03E6` | Wait for a key after a POST error (calls `F000:0B80`) | confirmed |
| `F000:044D` | Read straps → display type | confirmed |
| `F000:0793` | Read straps → start mode | confirmed |
| `F000:0830` | Option probes at `0xBFFFC` / `0x45678` | confirmed |
| `F000:086C` | Pointer table: `2000:0002`, `2002:0000`, `2010:0000`, `001A:0000`, `00A2:0000`, `00AA:0000`, `BFFF:000C`, `4567:0008` | confirmed |
| `F000:08A2` | Show a 3-character EBCDIC POST code (e.g. `C1 D9 D4`) | likely |
| `F000:08F1` | POST keyboard interrupt handler | confirmed |
| `F000:090E`, `0917`, `092A`, `0964` | Delay loops (`0964` is about 1 ms) | confirmed |
| `F000:0AF5`, `0B2A`, `0B4F` | Set the LED/error code at `0x20010` | confirmed |
| `F000:0B63` | Default keyboard vector restored after POST waits | confirmed |
| `F000:0B80` / `0BB9` / `0BF2` | Receive a keyboard byte, with timeout | confirmed |
| `F000:0CC3` | Send a byte to the keyboard | confirmed |
| `F000:169E` | Pointer table: `2000:0002`, `2002:0000`, `2010:0000`, `001A:0000`, `00A2:0000`, `00AA:0000`, `0000:0000` (vector table) | confirmed |
| `F000:1A32` | Reset RAM tests (`0x0AA0`, `0x7500`–`0x7FFF`) | confirmed |
| `F000:1B18` | ROM checksum table: (segment, word sum) for `C000`=1234, `D000`=5678, `E000`=9ABC, `F000`=DEF0 | confirmed |
| `F000:1C24` | RAM test table (see RAM above) | confirmed |
| `F000:26D6` | Pointer table: … `2002:0004` (`0x20024`), `0006:0000` (`0x60`), `0008:0000` (`0x80`) | confirmed |
| `C000:00AD`–`00B8` | IRET stubs (default interrupt handlers) | confirmed |
| `C000:051C`–`05CF` | Three 15-entry interrupt vector templates (one session / two sessions / display + printer), copied to vectors 0–14 by `C000:0058` (see INTERRUPTS.md) | confirmed |
| `C000:5702`, `5806`, `5E02`, `5E60`, `6C1F`, `6D22`; `D000:103D`, `5102`, `5902` | Interrupt handlers | likely |
| last 2 bytes of each 64K segment | Checksum padding (`9C25` and `961B` at the ends of the two files) | confirmed |

#### POST tests (`F000:0002`)

| # | Flags | Routine | What |
|---|---|---|---|
| 1 | `03 C2` | `F000:1C1C` | RAM test (passes in the emulator) |
| 2 | `03 50` | `F000:1E22` | passes in the emulator; not analysed |
| 3 | `03 C2` | `F000:1FA4` | Twinax wrap test (fails until the twinax engine is modelled) |
| 4 | `02 C2` | `F000:1FB2` | Twinax test, variant |
| 5 | `03 C2` | `F000:26FA` | not analysed |
| 6 | `03 C2` | `F000:2DFE` | not analysed |
| 7 | `03 00` | `F000:2EFE` | not analysed |
| 8 | `03 43` | `F000:3116` | not analysed |
| 9 | `03 01` | `F000:329E` | not analysed |

Flag byte 2: bit `80` = show LED `9B` on failure, bit `40` = continue
instead of halting.

---

## IBM 3486 / 3487 (IBM3486.bin)

`IBM3486.bin` is the complete 512K dump, mapped at `0x80000`–`0xFFFFF`
(segments 8000–F000). The firmware's own check is the 16-bit word sum of
the whole image = `0x619A`. The same ROM serves the 3486 and the 3487
(and, on other boards, the 3476/3477: model tables at `F000:FF40` and
`F000:FF80`). The emulator's "3486" model is in `internal/board/models.go`
(`Model3486`, `MonitorModel`). Everything here was confirmed by running
the ROM unmodified in the emulator unless marked otherwise.

### Identity: straps and monitor

| Straps `0x2000A` | `0x504` display type | Model (suffix table `F000:FF4C`) | Logo at power-on | Emulator |
|---|---|---|---|---|
| `0x42` | 2 (1 if `0x2012F` bit 1 = 1) | 3486 BA, mono, 24x80 only | "3486 Control Program", "3486 Microcode © Copyright IBM Corp. 1989 1992." | `Monitor3486` |
| `0x4A` + monitor ID bit 1 | 3 | 3487 HG, mono (green), 24x80 and 27x132 | "3487 Control Program" | `MonitorMono` |
| `0x4A` | 4 | 3487 HA | "3487 Control Program" | — |
| `0x48` | 5 | 3487 HW | "3487 Control Program" | — |
| `0x4C` | 6 | 3487 HC, **colour**, 24x80 and 27x132, monitor on the I2C bus | "3487 Control Program" | `MonitorColor` (default) |
| `0x44` | 7 | "XXX": POST fails | — | — |
| `0x46`, `0x40` | `0x505 = FF` | rejected: LED blink loop `F000:0AFF` | — | — |

- Bits 1–3 select the display type (`F000:09CE`–`0AF2`). The monitor ID
  is `0x2012F` bit 1, read at `F000:09EC` / `0A25` (`Model.MonitorID`).
- Bit 6 **clear** = a 3487 feature card is fitted (`F000:0F5E`); POST test
  3 (`F000:2EE6`) then wants the ID word `3487` at `6000:0000` and
  memory at `0x30000`, else error "EXP" / `C1`. Bit 6 is set in every
  emulated variant.
- `0x20145` bit 7 = board revision. Set: keyboard on vector `0Eh`, the
  second port on `0Dh`, two twinax channels (3477-compatible, emulated).
  Clear: keyboard `0Fh`, second port `0Eh`, a third twinax channel at RAM
  `0x1A0` and registers `0x2000B`/`0D`/`0F` (`F000:1692`, `1925`,
  `3134`, `D000:14AE`).

### POST

Script interpreter `F000:04DA` (script `F000:0038` for start mode 0,
test table `F000:0007`: flag word + test number per step). Test number
*n* → far-call index `cs:[0x125E+2n]` → routine `ss:[4·index+0x2F7C]`.
POST state: `0x500`–`0x55F` (`0050:0000`), DS=SS=3800.

| Test | Routine | What | Emulation |
|---|---|---|---|
| 1 | `F000:45FE` | colour monitor EEPROM (I2C `A0`), display type 6 only and only when the power-on counter `0x2F4` is non-zero: its sum, then byte `0x30` = `AA` (front-of-screen alignment done; `55` = not aligned) else "FOS", letter "D", POST stops | `Model.DefaultEEPROM` (`Default3487HCEEPROM`) |
| 2 | `F000:2C72` | RAM test (table `F000:2EBC`) | — |
| 3 | `F000:2EE6` | 3487 feature card ("EXP") | skipped by strap bit 6 |
| 4 | `F000:30CE` | twinax wrap ("COM"), as 3477 test 3 | `twinax.go` |
| 6 | `F000:3AF8` | video analyser + sync timing ("VDO") | `Model.VideoTest`, `VsyncCycles`, `SyncPolarity` |
| 8 | `F000:44F8` | setup sums (see NVRAM) | — |
| 9 | `F000:4C20` | keyboard port wrap (`0x20012`) | `keyboard.go` wrap |
| 10 | `F000:4C5D` | second port wrap (`0x20144`, "MWP"/"KWP") | `IOGA.aux` |

Error display: `F000:0B14` prints letters from `F000:0192` ("CLDI12KM01")
for the bits of `[0x51B]:[0x51F]`, and a 3-letter code is kept at
`0x520`. `[0x505] = FF` loops forever in `F000:0AFF` (LED `9B` blink).

Video test detail: `F000:3F44` strobes `0x2012F` bit 7, then times the
vertical sync pulse and the gap (`F000:3FFD`/`401C`, windows per display
type and mode at `F000:4318`): types 1/2 want a pulse of 3–9 polling
loops (about 550–1300 emulated cycles, `VsyncCycles = 850`), types 3–5
16–18 with negative polarity (`0x20128` bit 3, copied to `0x546`), type
6 2–65. The expected signature is at `[BP+1Bh]`.

### Memory map

| Range | What | Conf. |
|---|---|---|
| `0x00000`–`0x0003F` | Vectors. Run time: 06 timer `E000:0096`, 07 `E000:0852`, 09 `E000:1786`, 0C video `E000:0002`, 0D second port `E000:CDA6`, 0E keyboard `E000:9F82` | confirmed |
| `0x00060`–`0x0019F` | Twinax class table, microprograms and control blocks, as on the 3477 | confirmed |
| `0x00280`–`0x00D7F` | **Non-volatile** (the RAM test skips it): setup, serial, ROM sums, counter. See NVRAM.md | confirmed |
| `0x00500`–`0x0055F` | POST state (inside the NVRAM hole, rewritten at reset `F000:2A7C`) | confirmed |
| `0x08000`–`0x17FFF` | Video RAM; screen at `0800:4204`, status row `0800:6E04` | confirmed |
| `0x18000`–`0x1FFFF` | Font RAM, same layout as the 3477 | confirmed |
| `0x38000`–`0x4FFFF` | Stack/data `SS=3800` (`SP=1E80`, `2F80`), far-call table `0x3AF80`–`0x3BFFF` | confirmed |
| `0x60000`–`0x7FFFF` | 3487 feature card ROM (absent) | likely |

Cells are 3 bytes like the 3477, but encoded differently
(`board.Cells3486`, normalised to the 3477 format by `Video.Normalize`):

| Byte | Mono (types 1–5) | Colour (type 6) |
|---|---|---|
| 1 attribute | 5250 attribute low 5 bits; non-display (x7/xF) = `20`/`30`; `80` = symbol font (status row) | `01` reverse, `04` underline, `08` blink, `10` column separators, `20` non-display, `80` symbol font |
| 3 extra | `04` outside host fields and on Setup screens, else `00` | colour: bit 3 red, 2 green, 1 blue (`04` green, `0E` white, `08` red, `06` turquoise, `0C` yellow, `0A` pink, `02` blue) |

Setup screens: mono uses attribute `02` for the selected choice and
`01` for the cursor bar; colour uses yellow for selected choices, white
for the others, blue titles, green text.

Cell sizes (rule glyph in font 2 at `0C`): 3486 BA 9×16 dots (80 col);
3487 HG 12×24 (80) and 8×19 (132); 3487 HC 12×21 (80) and 8×18 (132).

### Memory-mapped hardware (differences from the 3477)

| Address | Use | Conf. |
|---|---|---|
| `0x2000A` | straps, see above | confirmed |
| `0x20010`/`0x20011` | tone / key click, as on the 3477 (clicks and the host alarm behave identically) | confirmed |
| `0x20100`–`0x20117` | CRTC timing words from the mode record (`F000:2495`–`278E`) | confirmed |
| `0x20117`/`0x20118` | cursor column/row | confirmed |
| `0x20127` | cursor: bit 6 on, bit 5 underline (clear = block), bit 4 blink | confirmed |
| `0x20128` | bit 3 = negative vertical sync (types 3–5) | confirmed |
| `0x2012F` | bit 3 vertical sync, bits 0–1 I2C / monitor ID, bits 4–7 analyser | confirmed |
| `0x20130`/`0x20134` | screen start `4204`, status row `6E04` (`4201`/`6E01` at 132 columns) | confirmed |
| `0x20136`/`0x20138` | video range engine, as on the 3477 | confirmed |
| `0x20144`/`0x20145`/`0x20146` | second keyboard-style port, most likely the **mouse** port (its POST wrap error is "MWP", the keyboard's "KWP"; Setup has "Setup input devices" and "Mouse Pointer" colours): data, control/status (bit 7 = board revision), acknowledge; interrupt enable `0x20007` bit 1. Nothing attached in the emulator | confirmed (registers), likely (mouse) |
