# IBM InfoWindow twinax terminals (3477 / 3486 / 3487) in the browser or as a macOS or Linux app

This project keeps the IBM 3477 and IBM 3486/3487 InfoWindow 5250
display stations alive as a web app. It runs the terminals' **original firmware
unmodified** in a Go 8088 emulator and shows the result in a browser,
or in a **native app** of its own that needs no browser, on macOS and
Linux (see [Native macOS app](#native-macos-app) and
[Native Linux app](#native-linux-app)).
The twinax cable to the AS/400 is replaced by **TN5250 over TCP/IP**:
you enter a host name or IP address and a port, like in
[web5250](../web5250).

## The terminals we emulate

![IBM 3477 InfoWindow display station with its 122-key keyboard](IBM_3477.jpg)

The **Terminal:** picker in the upper left corner of the page chooses
the model:

- **IBM 3477 InfoWindow** (shown above): a 5250 display station that
  connects to an AS/400 over twinax cable. Its screen shows 24×80 or
  27×132 characters, in green.
- **IBM 3486 / 3487 InfoWindow II**: the successor line. One firmware
  (`IBM3486.bin`) serves both models. It reads the board's straps to tell
  which monitor is attached, and names itself after it at power-on. The
  **Monitor:** picker next to the Terminal picker sets them:

  | Monitor | What the terminal is | Screen sizes | Power-on logo |
  |---|---|---|---|
  | 3487 colour (default) | IBM 3487 HC, colour | 24×80, 27×132 | 3487 Control Program |
  | 3487 mono | IBM 3487 HG, monochrome | 24×80, 27×132 | 3487 Control Program |
  | 3486 mono | IBM 3486 BA, monochrome | 24×80 | 3486 Control Program |

Both come with the 122-key IBM 5250 keyboard: 24 function keys, a block
of command keys on the left and a numeric keypad. The emulator runs the
original firmware, so the screen, the indicators, the Setup menus and
even the keyboard click behave like the real terminals.

```
browser keys -> emulated keyboard -> terminal ROM -> twinax poll response
             -> workstation-controller bridge -> TN5250 -> host
host -> bridge -> twinax station commands -> terminal ROM -> video RAM
     -> browser
```

A twinax terminal never sees the 5250 data stream directly. The
workstation controller handles fields, translates keystrokes and produces
AID keys, then drives the terminal with low-level station commands (Poll,
Write Data and Load Cursor, Load Address Counter, ...). The bridge in this
project therefore emulates that controller.

## Status

| Stage | What | State |
|---|---|---|
| 0 | ROM analysis tools, listings, checksums | done |
| 1 | 8088 CPU core: passes all 2,897,000 SingleStepTests 8088 cases | done |
| 2 | 3477 boots: memory map and gate arrays until POST passes | done |
| 3 | Video (CRTC, video RAM), keyboard and sound, shown live in the browser | done |
| 4 | Twinax station engine and workstation-controller bridge | done |
| 5 | TN5250 end to end, printing, copy and paste, Setup | done |
| 6 | 3486/3487 model (complete ROM dump `IBM3486.bin`), colour | done |

## ROM files

The ROMs are IBM firmware and are **not** committed to the repository
(see `.gitignore`). Keep them in the project directory:
`build.bash` embeds them into the binaries from there. Note
that distributing the binaries therefore distributes IBM's firmware.

| File | Size | Maps to | State |
|---|---|---|---|
| `ibm3477_part2.bin` | 128K | C0000-DFFFF | 3477, complete (word sums 1234, 5678) |
| `ibm3477_part1.bin` | 128K | E0000-FFFFF | 3477, complete (word sums 9ABC, DEF0) |
| `IBM3486.bin` | 512K | 80000-FFFFF | 3486/3487, complete (word sum 619A) |
| `3486.bin` | 512K | — | obsolete first 3486 dump, not used |

The 3486/3487 firmware checks itself by summing the 16-bit words of
80000-FFFFF and expecting **0x619A** (table at F000:2B97); the emulator
refuses an `IBM3486.bin` that fails this check. The first dump,
`3486.bin`, was read while the chip's A17 input was stuck high: every
64K block appears twice and segments 8000, 9000, C000 and D000 are
missing, so it cannot boot.

Each model is found on its own: a program that has only the 3477 ROMs
(or only `IBM3486.bin`) still starts and offers just that model in the
Terminal picker.

## Hardware (worked out from the ROMs)

Both models share the same design (the 3477 board per MAME's
`ibm3477.cpp` notes: AMD N8088-2, two IBM gate arrays, 64K SRAM). The
3486/3487 firmware is plain 8086 code too (no 80186 instructions). Its
board differs in a few places, all in [MEMORY.md](MEMORY.md):
- the straps at 0x2000A select the monitor and so the model (3486 BA,
  3487 HG/HA/HW mono, 3487 HC colour);
- a second serial port at 0x20144-0x20146 (the mouse port; only its
  self-test loopback is emulated);
- in colour, video RAM holds each cell's colour in its third byte;
- the setup memory is at 0x280-0xD7F.

The common design:

- **CPU:** 8088. The firmware uses only 8086 instructions and almost no
  I/O ports; all hardware is memory-mapped.
- **I/O gate array at 0x20000:**
  - interrupt mask at 0x20004 (word), plus enable and acknowledge bytes;
  - model straps (0x2000A), error/LED code (0x20010);
  - keyboard port at 0x20012-0x20014, AT-style protocol;
  - beeper (0x20015);
  - twinax line test (0x20020-0x2002B).
- **Video gate array (CRTC) at 0x20100:**
  - mode timing registers;
  - vsync status (0x2012F bit 3), cursor and an address engine.
- **Video RAM:** from 0x08000, with separate planes for characters and
  attributes.
- **Twinax:** per-station control blocks in low RAM (0x180, 0x190, ...)
  with DMA.
- **Font:** the character-generator font is not in either ROM, so cells
  are drawn with a web font.

## Tools

The tools need Python 3 with `capstone` (`pip install capstone`).

```sh
# 3477 listing (verifies the per-segment checksums first)
python3 tools/disasm3486.py --model 3477 --listing 3477.listing \
        ibm3477_part2.bin ibm3477_part1.bin

# 3486/3487 listing of the complete dump (checks the 619A word sum)
python3 tools/disasm3486.py --model 3486full --listing IBM3486.listing \
        IBM3486.bin

# 3486 listing of the old partial dump, plus the de-duplicated 256K image
python3 tools/disasm3486.py --model 3486 --listing 3486.listing \
        --image-out 3486_partial_ABEF.bin 3486.bin

# tests
python3 tools/test_disasm3486.py --model 3477 --listing 3477.listing \
        ibm3477_part2.bin ibm3477_part1.bin
python3 tools/test_disasm3486.py --model 3486 --listing 3486.listing \
        --image 3486_partial_ABEF.bin 3486.bin
```

The disassembler starts at the reset vector and follows code from there
(recursive descent). It then adds routine entries marked by `EB 00`, and
finally guessed entries after `ret`/`jmp` or `0xCC` filler. A guess is
kept only if it decodes cleanly, contains no 80186+ or implausible
opcodes, and every path ends properly; guessed entries are labelled
`ent_*`. Bytes it cannot reach are listed as `db`.

## Building and running

```sh
./build.bash                # macOS universal, Linux amd64, Linux arm64
```

The product is called **IBM3477_3486**. The script embeds the ROMs
(`ibm3477_part1.bin`, `ibm3477_part2.bin` and `IBM3486.bin`), runs
`go vet` and the tests, then builds into `bin/`
(`bin/<name>-<version>-<target>`). It also copies the macOS universal
binaries to `bin/webibm3477_3486` and `bin/appwebibm3477_3486`, and
builds the native macOS app `bin/IBM3477_3486.app` and the native Linux
apps `bin/ibm3477_3486-linux-<version>-<arch>.tar.gz` (amd64 and arm64).
The programs are:

| Binary | Purpose |
|---|---|
| `bin/webibm3477_3486` | Multi-user server. Every browser tab gets its own emulated terminal. |
| `bin/appwebibm3477_3486` | Desktop app. Serves only this computer (`127.0.0.1:53477`), opens the browser by itself, returns to the shell at once (it runs on in the background, logging to the user cache directory), and quits about 30 seconds after the last tab closes; `-foreground` keeps it in the shell. The URL carries a per-run secret, so other web pages cannot use the terminal. |
| `bin/IBM3477_3486.app` | Native macOS app: the terminal in its own window, with Dock icon and menus, and no browser at all. See [Native macOS app](#native-macos-app). |
| `bin/ibm3477_3486-linux-<version>-<arch>.tar.gz` | Native Linux app (GTK and WebKitGTK), the same without a browser on Linux. See [Native Linux app](#native-linux-app). |

```sh
./bin/webibm3477_3486 -listen :8050 -romdir . -host pub400.com -port 23
./bin/webibm3477_3486 -model 3486     # new tabs start as a 3486/3487
./bin/appwebibm3477_3486              # finds the ROMs in . or next to the binary
./bin/appwebibm3477_3486 -no-browser  # just print the URL (e.g. over ssh -L)
```

`-model` sets the model a new tab starts with (default 3477) when the
browser has no saved choice: the page remembers the model last picked
in it and uses that first. When `-model` is given, that model's ROMs
must be present; without it the programs fall back to a model whose
ROMs they have.

On a server open to the internet, start `webibm3477_3486` with `-lock`.
Otherwise any visitor can make the server open TCP connections to any
host and port, including addresses on its internal network. With
`-lock`, every terminal connects only to `-host`:`-port`, and `-host`
must be given explicitly. The page shows that host and port and does
not let visitors change them. `appwebibm3477_3486` has no `-lock`: it
only serves the local computer.

```sh
./bin/webibm3477_3486 -listen :8050 -host pub400.com -port 23 -lock
```

In the page you choose the terminal (IBM 3477 or IBM 3486) in the
**Terminal:** picker in the upper left corner and, for the 3486, the
monitor; switch it on; and enter the host, port and screen size.
Changing the terminal or monitor while it is on restarts it as the new
one. The screen size is the terminal type the TN5250 session announces
to the host:
- 24×80 announces `IBM-3179-2`;
- 27×132 announces `IBM-3477-FC` (3477 and both 3487 monitors; the
  3486 BA has 24×80 only).

The host sees only that terminal type: the 3486/3487 firmware never
sends its own model to the host. The screen itself is drawn from the
terminal's own video RAM and font RAM, and key presses go to the
emulated keyboard.

The ROMs are **built into the binaries**: the build script embeds them,
so the programs run anywhere without ROM files.
- `-romdir DIR` loads ROMs from a directory instead.
- A binary built without embedded ROMs looks in the current directory,
  then next to the program, then one directory up.

Both terminals run their power-on self-tests (POST) on the emulated
hardware; no ROM byte is changed. They show their logo ("3477 Control
Program", or "3486"/"3487 Control Program") and then the host's screen
after **Connect**.

### Native macOS app

![The native macOS app connected to pub400.com, showing the IBM i
sign-on screen in its own window, no browser](IBM3477_macos_app.png)

On a Mac, `bin/IBM3477_3486.app` is the easiest way to use the terminal. It
is a normal Cocoa application: the terminal opens in its own window,
with its own Dock icon and menu bar, and **no browser is needed**. It
runs on macOS 12 or later, on Intel and Apple Silicon (one universal
app). The app is self-contained: the emulator with its ROMs is inside
the bundle, so it can be copied to another Mac as it is.

`./build.bash` builds it together with everything else (through
`tools/make-macos-app.bash`; this needs `swiftc` from the Xcode command
line tools). To start it, double-click `bin/IBM3477_3486.app` in Finder,
or:

```sh
open bin/IBM3477_3486.app
```

To find it in Spotlight and Launchpad, copy it to your Applications
folder; to keep it in the Dock, start it, right-click its Dock icon and
choose Options › Keep in Dock:

```sh
cp -R bin/IBM3477_3486.app ~/Applications/
```

The app is signed ad hoc only, not notarized by Apple. On another Mac,
the first start may be refused: right-click the app, choose Open and
confirm (on newer macOS versions, allow it in System Settings › Privacy
& Security).

Compared with the browser:
- **Quitting:** ⌘Q, ⌘W or closing the window quits the app and the
  emulator with it, even while the terminal has the keyboard. There is
  no background server to wait for.
- **Toolbar:** at full size (13 px), since the window has no browser bar
  and tabs above it.
- **Settings:** the app keeps its own settings (host, port, model, size,
  colours, sound, keyboard mapping), apart from any browser's. It also
  remembers the window's size and position.
- **Printing:** Save as PDF / text opens the macOS Save panel. Open PDF
  to print, which needs a browser tab, saves the PDF instead. Print on
  works as in the browser.
- **Menus:** Edit (copy and paste, see
  [Mouse, copy and paste](#mouse-copy-and-paste)), View › Reload Page and
  Enter Full Screen, and the usual Window menu.
- **Errors:** if the emulator cannot start, a dialog says why.

How it works: the window is a WKWebView, the macOS system web view
(`macos/IBM3477_3486/main.swift`). It shows the same page as the
browser. The app starts the copy of `appwebibm3477_3486` in its bundle
as `appwebibm3477_3486 -embedded`. In that mode the server:
- serves only this computer, on `127.0.0.1:53478`, so it can run next
  to a browser-mode `appwebibm3477_3486` on 53477;
- prints its URL (with the per-run secret) for the app, and opens no
  browser;
- quits as soon as the app ends: the app holds the server's standard
  input, which closes when the app quits, crashes or is killed.

### Native Linux app

The Linux twin of the macOS app: the terminal in its own GTK window, with
an entry in the desktop's app menu, and **no browser needed**. The window
is a WebKitGTK web view (`linux/ibm3477_3486-gtk/main.c`); everything
else works as described for the macOS app above: the bundled
`appwebibm3477_3486 -embedded` on `127.0.0.1:53478`, quitting the app stops the emulator
(even when the app is killed), print jobs are saved through a Save
dialog, links to other sites open in the default browser, and the app
remembers its own settings and its window size
(`~/.config/ibm3477/window.ini`).

It runs on amd64 and arm64 Linux with glibc 2.35 or newer (Ubuntu 22.04,
Debian 12, Fedora 36 and later) and needs the WebKitGTK 4.1 library,
which most GNOME desktops already have:

```sh
sudo apt install libwebkit2gtk-4.1-0     # Debian, Ubuntu
sudo dnf install webkit2gtk4.1           # Fedora
```

To install, unpack the tarball for your machine and run `install.sh`. It
installs for your user only, no root needed: the programs go to
`~/.local/lib/ibm3477_3486`, a link `ibm3477_3486` to `~/.local/bin`,
and an "IBM 3477/3486" entry to the app menu.

```sh
tar xzf ibm3477_3486-linux-1.0.2-amd64.tar.gz
cd ibm3477_3486-linux-1.0.2-amd64
./install.sh              # ./install.sh --uninstall removes it again
ibm3477_3486              # or start "IBM 3477/3486" from the app menu
```

`./ibm3477_3486` also runs straight from the unpacked folder, without
installing. An install of the older `ibm3477` app is left alone;
`./install.sh --uninstall` removes it too. Settings and window size are
kept from the older app.

**Building:** C code using GTK cannot be cross-compiled from macOS like
the Go programs, so `./build.bash` compiles it in a Linux container: it
needs Docker running (on a Mac, for example `colima start`). Without
Docker the build skips the Linux apps and says so. The first build makes
a build image per architecture, which takes a few minutes; amd64 runs
emulated on Apple Silicon, so it is the slower one.

**Testing:** `tools/test-linux-app.bash` runs a tarball in a container on
a virtual display. It installs the app, starts it, powers the terminal
on and connects to pub400.com:23 (or a host and port you give), saves a
screenshot, and checks that the window size is remembered and that
quitting or killing the app stops the emulator:

```sh
tools/test-linux-app.bash bin/ibm3477_3486-linux-1.0.2-arm64.tar.gz shot.png
```

## Releasing

`./release.bash` publishes everything in `bin/` as a GitHub release of
this repository, tagged with the version (for example `1.0.1`), at the
current commit. App bundles are packed as
`IBM3477_3486-<version>-macos-universal.zip`; all other files are uploaded as
they are. It first checks that `bin/` was built from this version, that
everything is committed and pushed, and that the release does not exist
yet, lists the files, and asks before publishing. It needs the GitHub CLI
(`gh`), logged in.

```sh
./build.bash
./release.bash -n                    # dry run: check and list only
./release.bash -t "Native Linux app" # publish, with a title
```

## Documentation

- [MEMORY.md](MEMORY.md): every known RAM, ROM and hardware address and
  what it contains.
- [INTERRUPTS.md](INTERRUPTS.md): the interrupt system.
- [TWINAX.md](TWINAX.md): the twinax station engine and the emulated
  workstation controller.
- [NVRAM.md](NVRAM.md): the non-volatile setup memory and its format.
- [PRINTER.md](PRINTER.md): the printer port, its data, and printing.

The terminal's setup is kept per model in `~/.config/ibm<model>/nvram.bin`
(or `$XDG_CONFIG_HOME/ibm<model>/nvram.bin`): `ibm3477` for the 3477,
`ibm3486` for the 3486/3487 (all three monitors share it). It is created
on first start:
- 3477: One-Display, display addresses 0/0, Country Specific character
  set, printer address 0, printer character set PC, printer emulation
  5256, and serial number 78-1234567;
- 3486/3487: the firmware's own defaults, with display address 0; on the
  3487 monitors the cursor is a blinking block.

Changes made in Setup are saved to that file.

### Browser settings

Settings › Display sets the text colour of the monochrome terminals
(3477, 3487 mono, 3486 mono): IBM Green (default), DEC Amber (as on the
VT220), White or IBM 3279 Blue. Highlighted (high-intensity) text is
drawn clearly brighter than normal text, so, for example, the selected
choices in Setup stand out. With the 3487 colour monitor the terminal
draws in the colours its firmware chooses (the seven 5250 colours; in
Setup the selected choice is yellow). The same page switches the sound
on or off. The sound is the terminal's
own speaker as its firmware drives it: a key click, the alarm when the
host or an input error asks for one, and a short beep at power-on.
Browsers play audio only after a key press or click on the page. The
volumes are the terminal's Setup choices; the pitch (1 kHz) is a guess.
"Mute keyboard click" silences the click only; the alarm still sounds.
"Keyboard click" chooses between:
- **Synthetic**: a short 3 kHz click with a hollow resonance.
- **Realistic**: recordings of a real IBM 3477 and its 122-key keyboard,
  one of four keystrokes at random for each key. The recordings were cut
  from a video at leela.pocnet.net/~poc/3477.mov (0:34–0:45). They hold
  only the buckling-spring clack: a narrow 3,520 Hz tone that comes with
  just a third of the key presses in the video, and the room's background
  tones, were filtered out.

The browser (or the macOS app) remembers the last host and port, the terminal model and
size, the codepage, the text colour, the sound switch, the click mute
and the keyboard mapping (`localStorage`), so they are back after a
browser restart.

### Keyboard

The emulated keyboard is the 122-key IBM keyboard of both terminals, US
English. The
terminal sends its keys to the controller as 5250 twinax key codes; see
TWINAX.md. Default PC keys: F1-F12 = PF1-PF12, Shift+F1-F12 =
PF13-PF24, Page Up/Down = Roll Down/Up, Escape = Reset, right Alt or
Enter = Enter, End = Field Exit. All of them can be changed in Settings ›
Keyboard Mapping.

### 3270 (SNA) hosts are refused

This terminal speaks 5250 only. A host that turns out to be an IBM
mainframe behind TN3270 (SNA/VTAM) is hung up on at once, with "Refused:
… is a 3270 (SNA) host" in the status bar. It is recognized in one of
two ways:
- it asks for the TN3270E telnet option (40), which a 5250 host never
  does;
- its first data record lacks the 5250 record header (type 12A0), as a
  3270 Erase/Write does.

### Printing

While connected to a host, the **Print key** (Ctrl+P by default) prints
a copy of the screen (Settings › Print key: "Local copy"), or asks the
host to print it ("Send to host").
- With Terminal Mode **Display-Printer** in the terminal's Setup (and a
  Printer Address different from the display's), the copy goes to the
  terminal's own printer: the 3477 formats it with its Setup Printer
  choices and sends it to its printer (IBM Proprinter commands). The
  emulator collects that; when the printer has been quiet for 2 seconds
  the print job is ready.
- In the other modes the emulator makes the print job from the screen
  directly (10 characters, 6 lines per inch).

**Host printing:** set Settings › "AS/400 printer device" to a printer
device name (for example `PRT3477`). Connect then also opens a TN5250
printer session as that device. Spooled files the host prints on it come
out of the terminal's printer in Display-Printer mode (formatted by the
3477), otherwise directly, and show the same print job dialog.

The page then shows the print job:
- **Save as PDF / text:** in Chrome and Brave you name the file and
  choose the folder; other browsers download it.
- **Print on:** one of this computer's printers (CUPS on macOS and
  Linux). `webibm3477_3486 -lock` does not offer the server's printers.
- **Open PDF to print:** a new tab with the PDF and the browser's own
  print dialog.

In the [native macOS app](#native-macos-app), saving always opens the
macOS Save panel, and Open PDF to print saves the PDF instead.

Settings › Print jobs (or "Do this every time") makes one of these
automatic. The Setup Printer choices (lines and characters per inch,
quality, character height) shape the output, as on a real 3477; see
PRINTER.md.

### Mouse, copy and paste

- A click on the screen moves the cursor there (while connected).
- Dragging selects a rectangle; ⌘C (macOS) or Ctrl+C copies it. Password
  fields are never copied.
- ⌘V or Ctrl+V types the clipboard into the terminal, one character
  every 10 ms (the browser asks no clipboard permission):
  - Characters on the US keyboard are typed as keys, so the terminal and
    the controller apply their usual field rules.
  - Other characters (ä, ö, ü, ß, é, …) go straight to the host session,
    in order.
  - Line breaks become New Line, tabs Tab.
  - A paste stops at the first character the field rejects, as typing
    would.
  - Pasted characters make no key click; only typing clicks.
- **CALC** below the screen (3486/3487 only) presses the terminal's
  Alt+F1, which opens its calculator on the status row (numbers on the
  keypad); click CALC again to exit. Page Down (the terminal's Roll Up
  key) shows the calculator's help, F3 closes it.

### Entering Setup

The terminal has two setup menus, as on a real 3477 or 3486/3487:

| Menu | How to open it | What it offers |
|---|---|---|
| **Offline Setup** | Press **any key right after ⏻ Power on**, before the IBM logo appears (3477: within about 3 seconds; 3486/3487: while the self-tests run, about 6 to 13 seconds after power-on). Once the logo ("3477 Control Program", "3486"/"3487 Control Program") is shown it is too late: power off and on again. | Customize workstation (terminal mode, addresses, character sets, printer), Update serial number, Test workstation |
| **Online Setup** | Click **SETUP** below the screen at any time (it presses the terminal's Setup key, scan code 01, on both terminals). The Setup function can also be bound to a PC key in Settings › Keyboard Mapping. | Setup display (on the 3486/3487 also cursor style and blink, and Color Mapping on the colour monitor), Browse display information |

In both menus, move the cursor to a choice and press the space bar to
select it. F3 exits. While a menu is open, the terminal's status row
shows `SETUP`. With a valid configuration the terminal does not show
`SETUP` at power-on; it goes straight to the normal screen.
