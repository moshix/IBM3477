// Package web serves an emulated IBM InfoWindow twinax terminal in the
// browser: the page, its static files, and one WebSocket per terminal.
// It is shared by the public server (cmd/webibm3477_3486) and the desktop
// launcher (cmd/appwebibm3477_3486).
package web

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"ibm3486/internal/board"
	"ibm3486/internal/emu"
	"ibm3486/internal/printer"
	"ibm3486/internal/tn5250"
)

//go:embed static
var staticFiles embed.FS

// Config holds the server defaults.
type Config struct {
	Model   string // default terminal model ("3477" or "3486")
	RomDir  string // ROM directory override; "" = built-in ROMs, then disk
	Host    string // default TN5250 host shown in the page
	Port    int    // default TN5250 port
	Version string // build version shown in the page
	HostTLS bool   // connect to the TN5250 host over TLS
	// Lock restricts connections to Host:Port: the host and port the
	// browser sends are ignored, so visitors of a public server cannot
	// make it open connections to other (e.g. internal) addresses.
	Lock bool
	// ExtraHead is HTML inserted before </head> (the desktop app adds its
	// tab-presence script here).
	ExtraHead string
	// LocalPrinters lets the page print jobs on this computer's printers
	// (CUPS). Off for a locked public server: visitors must not print
	// on the server's printers. Saving a job as a file always works.
	LocalPrinters bool
}

// Server serves the terminal page and its WebSocket.
type Server struct {
	cfg    Config
	static fs.FS
}

// New builds a server with the given defaults.
func New(cfg Config) *Server {
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // the embedded directory always exists
	}
	return &Server{cfg: cfg, static: sub}
}

// Handler returns the routes: "/" (page), "/static/" (assets) and "/ws".
func (s *Server) Handler() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.Page)
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(s.static))))
	mux.HandleFunc("/ws", s.WS)
	return mux
}

type pageDefaults struct {
	Model   string `json:"model"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Version string `json:"version"`
	Locked  bool   `json:"locked,omitempty"` // host and port fixed by the server
	// Models lists the models whose ROMs this server has, sorted
	// (["3477","3486"]); the page offers only these
	Models []string `json:"models"`
	// Monitors: the monitor choices per model, default first (models
	// without an entry have none); Sizes: the screen sizes per sizeKey
	// ("3477", "3486:color", ...)
	Monitors map[string][]string `json:"monitors"`
	Sizes    map[string][]string `json:"sizes"`
}

// Page returns index.html with the server defaults injected as a JS
// global before </head>.
func (s *Server) Page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	page, err := fs.ReadFile(s.static, "index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// json.Marshal escapes <, > and & so the values cannot end the script
	defaults, _ := json.Marshal(pageDefaults{
		Model: s.cfg.Model, Models: AvailableModels(s.cfg.RomDir),
		Monitors: monitorsByModel, Sizes: sizesByKey,
		Host: s.cfg.Host, Port: s.cfg.Port, Version: s.cfg.Version,
		Locked: s.cfg.Lock,
	})
	inject := "<script>window.WEBTWINAX_DEFAULTS=" + string(defaults) + ";</script>" +
		s.cfg.ExtraHead + "</head>"
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, strings.Replace(string(page), "</head>", inject, 1))
}

// clientMsg is a message from the browser.
type clientMsg struct {
	Type  string `json:"type"` // "power", "poweroff", "key", "paste", "cursor", "connect", "disconnect", "printers", "jobfile", "jobprint", "jobdrop", "printkey"
	Model string `json:"model,omitempty"`
	Code  string `json:"code,omitempty"` // KeyboardEvent.code
	Down  bool   `json:"down,omitempty"`
	Host  string `json:"host,omitempty"`
	Port  string `json:"port,omitempty"`
	Size  string `json:"size,omitempty"` // "24x80" or "27x132"
	// Codepage is the host EBCDIC codepage ("37", "273", ...)
	Codepage string `json:"codepage,omitempty"`
	// Text is clipboard text to type into the terminal ("paste")
	Text string `json:"text,omitempty"`
	// Row, Col: screen cell clicked ("cursor"), 0-based
	Row int `json:"row,omitempty"`
	Col int `json:"col,omitempty"`
	// Job, Format, Printer: print job requests ("jobfile": Format "pdf"
	// or "txt"; "jobprint": on Printer; "jobdrop")
	Job     int    `json:"job,omitempty"`
	Format  string `json:"format,omitempty"`
	Printer string `json:"printer,omitempty"`
	// PrintKey is what the Print key does in Display-Printer mode:
	// "local" (a copy on the terminal's printer) or "host" ("power",
	// "printkey")
	PrintKey string `json:"printKey,omitempty"`
	// PrinterDevice is the host's printer device for a printer session
	// started with "connect" ("" = none)
	PrinterDevice string `json:"printerDevice,omitempty"`
	// Monitor ("power"): the display of a model with a choice (the
	// 3486: "color", "mono", "3486"); "" = the model's default
	Monitor string `json:"monitor,omitempty"`
}

// serverMsg is a message to the browser.
type serverMsg struct {
	Type  string `json:"type"` // "screen", "font", "status", "traffic", "sound", "power", "printjob", "printers", "jobfile"
	Rows  int    `json:"rows,omitempty"`
	Cols  int    `json:"cols,omitempty"`
	CellW int    `json:"cellw,omitempty"` // dots per character cell
	CellH int    `json:"cellh,omitempty"` // scan lines per character row
	// Cursor position from the terminal's CRTC (cursor shown when CurOn)
	CurRow int    `json:"currow"`
	CurCol int    `json:"curcol"`
	CurOn  bool   `json:"curon"`
	Cells  string `json:"cells,omitempty"` // base64, 3 bytes per cell
	// Colour display ("screen"): Color is set on a colour monitor;
	// Colors is base64, one colour index per cell (0 green, 1 white,
	// 2 red, 3 turquoise, 4 yellow, 5 pink, 6 blue, 0xFF none), sent only
	// when it changed; Palette the RGB of each index, sent after power-on
	// and when it changes. The page keeps both until new ones come.
	Color   bool         `json:"color,omitempty"`
	Colors  string       `json:"colors,omitempty"`
	Palette *[7][3]uint8 `json:"palette,omitempty"`
	// Cursor shape ("screen"): block instead of underline, blinking;
	// only for models whose firmware sets it (cursorShapeModels), absent
	// on the others
	CursorBlock *bool `json:"cursorBlock,omitempty"`
	CursorBlink *bool `json:"cursorBlink,omitempty"`
	// Lines is the displayed text per row, for copying a selection
	Lines []string `json:"lines,omitempty"`
	Font  string   `json:"font,omitempty"` // base64 font RAM
	LED   int      `json:"led"`
	// TX/RX are the bytes sent to / received from the host ("traffic")
	TX   uint64 `json:"tx"`
	RX   uint64 `json:"rx"`
	Text string `json:"text,omitempty"`
	// Tone/Volume/Clicks: the terminal's speaker ("sound"): tone on or
	// off, volume 0-31, key clicks so far
	Tone   bool   `json:"tone,omitempty"`
	Volume int    `json:"volume,omitempty"`
	Clicks uint32 `json:"clicks,omitempty"`
	// Print jobs: a finished job ("printjob": Job, Pages, Name), a job
	// file ("jobfile": Job, Format, Name, Data base64), this computer's
	// printers ("printers": Printers, DefaultPrinter; Local false when
	// printing here is not offered)
	Job            int      `json:"job,omitempty"`
	Pages          int      `json:"pages,omitempty"`
	Name           string   `json:"name,omitempty"`
	Format         string   `json:"format,omitempty"`
	Data           string   `json:"data,omitempty"`
	Printers       []string `json:"printers,omitempty"`
	DefaultPrinter string   `json:"defaultPrinter,omitempty"`
	Local          bool     `json:"local,omitempty"`
	// Model, Monitor and On ("power"): the terminal model of this tab,
	// its monitor ("" for a model without a choice) and whether it is
	// switched on, sent after every power and poweroff request
	Model   string `json:"model,omitempty"`
	Monitor string `json:"monitor,omitempty"`
	On      bool   `json:"on,omitempty"`
}

// terminalTypes maps a screen size to the TN5250 terminal type announced
// to the host.
var terminalTypes = map[string]string{"24x80": "IBM-3179-2", "27x132": "IBM-3477-FC"}

// monitorsByModel lists the monitors of the models that have a choice,
// the default (what emu.New builds) first. A model without an entry has
// one fixed display.
var monitorsByModel = map[string][]string{
	"3486": {board.MonitorColor, board.MonitorMono, board.Monitor3486},
}

// monitorNames name the monitors in status texts.
var monitorNames = map[string]string{
	board.MonitorColor: "3487 HC colour",
	board.MonitorMono:  "3487 HG mono",
	board.Monitor3486:  "3486 BA",
}

// sizesByKey lists the screen sizes of each display, keyed by sizeKey:
// "model" for a model without a monitor choice, "model:monitor" for one
// with. The 3486 BA is 24x80 only; the 3487 monitors also show 27x132,
// announced as IBM-3477-FC as on the 3477. The page gets this table as
// the "sizes" default.
var sizesByKey = map[string][]string{
	"3477":                       {"24x80", "27x132"},
	"3486:" + board.MonitorColor: {"24x80", "27x132"},
	"3486:" + board.MonitorMono:  {"24x80", "27x132"},
	"3486:" + board.Monitor3486:  {"24x80"},
}

// cursorShapeModels are the models whose snapshots report the cursor
// shape the firmware set; on the 3477 those bits are not decoded, so its
// screens carry no shape (false would claim a steady underline).
var cursorShapeModels = map[string]bool{"3486": true}

// resolveMonitor checks monitor against model and returns the monitor
// the terminal gets: "" for a model without a choice (where only ""
// is accepted), the model's default for "".
func resolveMonitor(model, monitor string) (string, error) {
	mons, ok := monitorsByModel[model]
	switch {
	case !ok && monitor == "":
		return "", nil
	case ok && monitor == "":
		return mons[0], nil
	case ok && slices.Contains(mons, monitor):
		return monitor, nil
	}
	return "", errors.New(fit79(fmt.Sprintf("Unknown monitor %q for the IBM %s", monitor, model)))
}

// sizeKey is the sizesByKey key of a model and its resolved monitor.
func sizeKey(model, monitor string) string {
	if monitor == "" {
		return model
	}
	return model + ":" + monitor
}

// terminalType validates a screen size for a model and its resolved
// monitor and returns the TN5250 terminal type for it.
func terminalType(model, monitor, size string) (string, error) {
	if slices.Contains(sizesByKey[sizeKey(model, monitor)], size) {
		return terminalTypes[size], nil
	}
	if monitor != "" {
		// size comes from the browser: fit79 bounds its length
		return "", errors.New(fit79(fmt.Sprintf("the IBM %s with a %s monitor does not support screen size %s",
			model, monitorNames[monitor], size)))
	}
	return "", errors.New(fit79(fmt.Sprintf("the IBM %s does not support screen size %s", model, size)))
}

// modelNames returns the names of all emulated models, sorted.
func modelNames() []string {
	return slices.Sorted(maps.Keys(board.Models))
}

// AvailableModels lists, sorted, the models whose ROMs are found for
// romDir (board.ROMSource looks for each model on its own, so a binary
// with only the 3477 ROMs built in still offers the 3477). Never nil, so
// the page always gets a JSON array.
func AvailableModels(romDir string) []string {
	avail := []string{}
	for _, name := range modelNames() {
		if _, _, err := board.ROMSource(romDir, name); err == nil {
			avail = append(avail, name)
		}
	}
	return avail
}

// StartupModel picks the default model a server starts with and
// describes where its ROMs come from. A model given explicitly (-model)
// must be available. Otherwise the default falls back to the first
// available model, so a binary with only one model's ROMs still starts.
// Models without ROMs are logged and later refused per tab with a
// status message (modelROMs); only having no model at all is an error.
func StartupModel(romDir, model string, explicit bool) (string, string, error) {
	if _, ok := board.Models[model]; !ok {
		return "", "", fmt.Errorf("unknown model %q (use %s)", model,
			strings.Join(modelNames(), " or "))
	}
	_, where, err := board.ROMSource(romDir, model)
	if err == nil {
		logUnavailable(romDir)
		return model, where, nil
	}
	if explicit {
		return "", "", err
	}
	for _, name := range modelNames() {
		if _, w, e := board.ROMSource(romDir, name); e == nil {
			log.Printf("IBM %s not available, defaulting to IBM %s", model, name)
			logUnavailable(romDir)
			return name, w, nil
		}
	}
	return "", "", err
}

// logUnavailable tells the operator which models the page cannot offer
// and why (the full ROMSource error with the paths searched).
func logUnavailable(romDir string) {
	for _, name := range modelNames() {
		if _, _, err := board.ROMSource(romDir, name); err != nil {
			log.Printf("IBM %s not offered: %v", name, err)
		}
	}
}

// modelROMs returns the ROMs of model for one tab, or an error worded
// for the page's status line: within 79 columns and without the server's
// file paths (they are in the startup log).
func (s *Server) modelROMs(model string) (fs.FS, error) {
	if _, ok := board.Models[model]; !ok {
		return nil, errors.New(fit79(fmt.Sprintf("Unknown terminal model %q", model)))
	}
	roms, _, err := board.ROMSource(s.cfg.RomDir, model)
	if err != nil {
		return nil, fmt.Errorf("IBM %s is not available: its ROMs are not installed", model)
	}
	return roms, nil
}

var upgrader = websocket.Upgrader{CheckOrigin: sameOrigin}

// sameOrigin accepts WebSocket upgrades only from pages this server
// served (Origin host == Host). Non-browser clients send no Origin.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	o = strings.TrimPrefix(strings.TrimPrefix(o, "http://"), "https://")
	return strings.EqualFold(o, r.Host)
}

// maxClientMessage is the largest message accepted from the browser.
const maxClientMessage = 128 << 10

// writeWait is how long one message to the browser may take to write
// before the browser counts as gone (a variable for tests).
var writeWait = 10 * time.Second

// WS runs one emulated terminal for the life of a WebSocket connection.
func (s *Server) WS(w http.ResponseWriter, r *http.Request) {
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	// browser messages are small (a paste is cut to emu.MaxPasteChars
	// characters by the page); a larger one ends the connection
	ws.SetReadLimit(maxClientMessage)

	// A single writer goroutine owns the socket. done closes when it
	// stops, so senders never block on a dead connection. A browser that
	// stops reading fails the write deadline: the socket is then closed,
	// which also ends the read loop and with it the session, so the
	// machine goroutine never waits in must() for more than writeWait.
	out := make(chan serverMsg, 8)
	screens := newScreenSlot() // the latest screen not yet written
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(done)
		runWriter(out, screens, func(m serverMsg) error {
			ws.SetWriteDeadline(time.Now().Add(writeWait))
			if err := ws.WriteJSON(m); err != nil {
				ws.Close()
				return err
			}
			return nil
		})
	}()
	// must: deliver unless the socket is gone (fonts, status).
	must := func(m serverMsg) {
		select {
		case out <- m:
		case <-done:
		}
	}

	var mach *emu.Machine
	curModel := s.cfg.Model
	// the default monitor of the default model ("" = no choice)
	curMonitor, _ := resolveMonitor(curModel, "")
	var jobs jobStore // this session's print jobs (print.go)
	// printWG: lp runs in goroutines that report with must(); they are
	// waited for before out is closed
	var printWG sync.WaitGroup
	var printing atomic.Bool // an lp command is running
	// The TN5250 host session runs in its own goroutine (sessWG); it is
	// disconnected and waited for before out is closed.
	var host *tn5250.Client
	var sessWG sync.WaitGroup
	// prnSess is the host printer session (stage 4), started with the
	// display session when a printer device name is set
	var prnSess *tn5250.PrintClient
	hangUp := func() {
		if host != nil {
			host.Disconnect()
			host = nil
		}
		if prnSess != nil {
			prnSess.Disconnect()
			prnSess = nil
		}
		sessWG.Wait()
	}
	defer func() {
		hangUp()
		if mach != nil {
			mach.Stop() // waits for the machine goroutine: no more sends
		}
		printWG.Wait() // and for print commands still running
		close(out)
		wg.Wait()
	}()

	for {
		// A message that does not decode is skipped: only a broken
		// connection ends the session (and with it the host session).
		_, raw, err := ws.ReadMessage()
		if err != nil {
			return
		}
		var m clientMsg
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		switch m.Type {
		case "power":
			// The model is per tab: the page sends the one selected
			// there, and each model finds its ROMs on its own.
			mdl := m.Model
			if mdl == "" {
				mdl = s.cfg.Model
			}
			roms, err := s.modelROMs(mdl)
			var mon string
			if err == nil {
				mon, err = resolveMonitor(mdl, m.Monitor)
			}
			if err != nil {
				// checked before anything is switched off: a terminal
				// that is on keeps running as the model it was
				must(serverMsg{Type: "status", Text: err.Error()})
				must(serverMsg{Type: "power", Model: curModel, Monitor: curMonitor, On: mach != nil})
				continue
			}
			hangUp()
			if mach != nil {
				mach.Stop()
				mach = nil
			}
			// a screen of the old machine not yet written must not
			// reach the page after the new one started
			screens.clear()
			nm, err := emu.NewMonitor(mdl, mon, roms)
			if err != nil {
				// ROMs found but unusable (e.g. a dump that fails its
				// checksum): the old terminal is already off
				must(serverMsg{Type: "status", Text: fit79("IBM " + mdl + ": " + err.Error())})
				must(serverMsg{Type: "power", Model: mdl, Monitor: mon})
				continue
			}
			nm.SetCodepage(m.Codepage) // decodes the screen for copying
			nm.SetPrintKeyToHost(m.PrintKey == "host")
			nm.SetPrintHandler(func(doc *printer.Document) {
				j := jobs.add(doc)
				must(serverMsg{Type: "printjob", Job: j.id, Pages: len(doc.Pages), Name: j.name})
			})
			mach, curModel, curMonitor = nm, mdl, mon
			must(serverMsg{Type: "status", Text: "IBM " + mdl + " powered on"})
			must(serverMsg{Type: "power", Model: mdl, Monitor: mon, On: true})
			var lastSound board.Sound
			// What the page has of the colour data of this power-on:
			// the per-cell colours and the palette go out only when they
			// differ from what was last handed to the screen slot. A
			// screen the slot replaces before it is written hands its
			// colours and palette on to the newer one (screenSlot.put),
			// so they still reach the page.
			var sentColors []byte        // owned by its snapshot, never changed
			var sentPalette *[7][3]uint8 // a copy: nil = not sent yet
			mach.Start(func(snap *emu.Snapshot) {
				if snap.Sound != lastSound {
					// never dropped: a lost "tone off" would not end
					lastSound = snap.Sound
					must(serverMsg{Type: "sound", Tone: snap.Sound.ToneOn,
						Volume: int(snap.Sound.Volume), Clicks: snap.Sound.Clicks})
				}
				if snap.Font != nil {
					must(serverMsg{Type: "font", Font: base64.StdEncoding.EncodeToString(snap.Font)})
				}
				scr := serverMsg{Type: "screen", Rows: snap.Rows, Cols: snap.Cols,
					CellW: snap.CellWidth, CellH: snap.CellHeight,
					CurRow: snap.CursorRow, CurCol: snap.CursorCol, CurOn: snap.CursorOn,
					Lines: snap.Text,
					LED:   int(snap.LED), Cells: base64.StdEncoding.EncodeToString(snap.Cells),
					Color: snap.Color}
				if cursorShapeModels[mdl] {
					block, blink := snap.CursorBlock, snap.CursorBlink
					scr.CursorBlock, scr.CursorBlink = &block, &blink
				}
				newColors := snap.Color && snap.Colors != nil &&
					(sentColors == nil || !bytes.Equal(snap.Colors, sentColors))
				if newColors {
					scr.Colors = base64.StdEncoding.EncodeToString(snap.Colors)
				}
				var pal *[7][3]uint8
				if snap.Palette != nil && (sentPalette == nil || *snap.Palette != *sentPalette) {
					// a copy: the message is encoded later, by the writer
					p := *snap.Palette
					pal, scr.Palette = &p, &p
				}
				screens.put(scr)
				if newColors {
					sentColors = snap.Colors
				}
				if pal != nil {
					sentPalette = pal
				}
			})
		case "poweroff":
			hangUp()
			if mach != nil {
				mach.Stop()
				mach = nil
			}
			screens.clear()
			must(serverMsg{Type: "status", Text: "Powered off"})
			must(serverMsg{Type: "power", Model: curModel, Monitor: curMonitor})
		case "paste":
			if mach != nil {
				switch truncated, busy := mach.Paste(m.Text); {
				case busy:
					must(serverMsg{Type: "status", Text: "Paste ignored: the previous paste is still being typed"})
				case truncated:
					must(serverMsg{Type: "status", Text: fmt.Sprintf("Pasting only the first %d characters", emu.MaxPasteChars)})
				}
			}
		case "cursor":
			// a click on the screen moves the 5250 cursor there (the
			// controller then moves the terminal's cursor)
			if host != nil {
				host.MoveCursor(m.Row, m.Col)
			}
		case "printers":
			msg := serverMsg{Type: "printers", Local: s.cfg.LocalPrinters}
			if s.cfg.LocalPrinters {
				msg.Printers, msg.DefaultPrinter = listPrinters()
			}
			must(msg)
		case "jobfile":
			if j := jobs.get(m.Job); j != nil {
				data, name := jobFile(j, m.Format)
				must(serverMsg{Type: "jobfile", Job: j.id, Format: m.Format, Name: name, Data: encodeFile(data)})
			} else {
				// no data: the page drops its pending save or tab
				must(serverMsg{Type: "jobfile", Job: m.Job, Format: m.Format})
				must(serverMsg{Type: "status", Text: "That print job is no longer available"})
			}
		case "jobprint":
			j := jobs.get(m.Job)
			switch {
			case j == nil:
				must(serverMsg{Type: "status", Text: "That print job is no longer available"})
			case !s.cfg.LocalPrinters:
				must(serverMsg{Type: "status", Text: "Printing on this computer is not offered"})
			case !printing.CompareAndSwap(false, true):
				// one print command at a time: a looping client cannot
				// start lp processes without limit
				must(serverMsg{Type: "status", Text: "A print is still being sent; try again"})
			default:
				// lp can take a moment: report from a goroutine
				printWG.Add(1)
				go func(j *printJob, prn string) {
					defer printWG.Done()
					defer printing.Store(false)
					if err := printJobOn(j, prn); err != nil {
						must(serverMsg{Type: "status", Text: fit79("Print failed: " + err.Error())})
						return
					}
					must(serverMsg{Type: "status", Text: fit79("Printed " + j.name + " on " + prn)})
				}(j, m.Printer)
			}
		case "jobdrop":
			jobs.drop(m.Job)
		case "printkey":
			if mach != nil {
				mach.SetPrintKeyToHost(m.PrintKey == "host")
			}
		case "key":
			if mach != nil {
				if codes := emu.ScanCodes(m.Code, m.Down); codes != nil {
					mach.Key(codes)
				}
			}
		case "connect":
			tt, err := terminalType(curModel, curMonitor, m.Size)
			if err != nil {
				must(serverMsg{Type: "status", Text: err.Error()})
				continue
			}
			if mach == nil {
				must(serverMsg{Type: "status", Text: "Switch the terminal on first"})
				continue
			}
			hangUp()
			mach.Attach(nil)
			if s.cfg.Lock {
				// only the server's own host: never what the browser sent
				m.Host, m.Port = s.cfg.Host, strconv.Itoa(s.cfg.Port)
			}
			target := net.JoinHostPort(m.Host, m.Port)
			must(serverMsg{Type: "status", Text: "Connecting to " + target + " as " + tt})
			cl := tn5250.NewClient(strings.TrimPrefix(tt, "IBM-"), m.Codepage) // "" = 37
			host = cl
			sessWG.Add(1)
			go s.hostSession(cl, mach, m.Host, m.Port, target, &sessWG, must)
			// a printer session needs no sign-on: on a locked public
			// server a visitor could take over any printer device and
			// receive its spooled output, so none is opened there
			if dev, ok := printerDevice(m.PrinterDevice); ok && s.cfg.Lock {
				must(serverMsg{Type: "status", Text: "Printer " + dev + ": not offered on this server"})
			} else if ok {
				prnSess = tn5250.NewPrintClient(dev, m.Codepage)
				sessWG.Add(1)
				go s.printerSession(prnSess, mach, m.Host, m.Port, dev, &sessWG, must)
			}
		case "disconnect":
			hangUp()
			if mach != nil {
				mach.Attach(nil)
			}
			must(serverMsg{Type: "status", Text: "Disconnected"})
		}
	}
}

// hostSession connects a TN5250 session, attaches it to the terminal's
// twinax port through the emulated workstation controller, and runs it
// until the host or the user hangs up. Status texts stay within 79
// columns.
func (s *Server) hostSession(cl *tn5250.Client, mach *emu.Machine, host, port, target string,
	wg *sync.WaitGroup, status func(serverMsg)) {
	defer wg.Done()
	if err := cl.Connect(host, port, s.cfg.HostTLS); err != nil {
		if errors.Is(err, tn5250.ErrHungUp) {
			// the user hung up (disconnect, power, tab closed) while the
			// dial or TLS handshake ran: hangUp's Disconnect aborted it
			return
		}
		status(serverMsg{Type: "status", Text: "Cannot connect to " + target + ": " + shortErr(err)})
		return
	}
	mach.Attach(cl)
	status(serverMsg{Type: "status", Text: "Connected to " + target})
	// report the byte counts once a second while the session runs
	stopTraffic := make(chan struct{})
	var trafficWG sync.WaitGroup
	trafficWG.Add(1)
	go func() {
		defer trafficWG.Done()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stopTraffic:
				return
			case <-tick.C:
				tx, rx := cl.Traffic()
				status(serverMsg{Type: "traffic", TX: tx, RX: rx})
			}
		}
	}()
	err := cl.Run()
	close(stopTraffic)
	trafficWG.Wait()
	tx, rx := cl.Traffic()
	status(serverMsg{Type: "traffic", TX: tx, RX: rx})
	mach.Attach(nil)
	if errors.Is(err, tn5250.ErrNot5250Host) {
		// a mainframe/SNA host behind TN3270: refused and hung up on
		status(serverMsg{Type: "status", Text: fit79("Refused: " + target +
			" is a 3270 (SNA) host, not a 5250 host")})
		return
	}
	if err != nil {
		status(serverMsg{Type: "status", Text: "Host session ended: " + shortErr(err)})
		return
	}
	status(serverMsg{Type: "status", Text: "Disconnected from " + target})
}

// fit79 cuts a status text to 79 columns.
func fit79(t string) string {
	if r := []rune(t); len(r) > 79 {
		return string(r[:76]) + "..."
	}
	return t
}

// shortErr keeps error texts short enough for a 79-column status line.
func shortErr(err error) string {
	t := err.Error()
	if len(t) > 50 {
		t = t[:47] + "..."
	}
	return t
}
