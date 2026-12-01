package web

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"ibm3486/internal/board"
)

// romDirWith makes a ROM directory holding the files of the given
// models. ROMSource only checks that the files exist, so empty files do
// for availability tests; real ones are linked from the repository root
// when present (link true), for tests that power the terminal on.
func romDirWith(t *testing.T, link bool, models ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range models {
		for _, r := range board.Models[name].ROMs {
			dst := filepath.Join(dir, r.Name)
			if link {
				src, err := filepath.Abs(filepath.Join("../..", r.Name))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(src); err != nil {
					t.Skipf("IBM %s ROM %s not present", name, r.Name)
				}
				if err := os.Symlink(src, dst); err != nil {
					t.Fatal(err)
				}
				continue
			}
			if err := os.WriteFile(dst, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

// pageModels returns the "models" list of the defaults injected into
// the page.
func pageModels(t *testing.T, srv *Server) []string {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Page(rec, httptest.NewRequest("GET", "/", nil))
	body := rec.Body.String()
	const start = "window.WEBTWINAX_DEFAULTS="
	i := strings.Index(body, start)
	if i < 0 {
		t.Fatal("defaults not injected")
	}
	js := body[i+len(start):]
	js = js[:strings.Index(js, ";</script>")]
	var d pageDefaults
	if err := json.Unmarshal([]byte(js), &d); err != nil {
		t.Fatalf("defaults %s: %v", js, err)
	}
	if !strings.Contains(js, `"models":[`) {
		t.Fatalf("models is not a JSON array: %s", js)
	}
	return d.Models
}

// TestPageListsAvailableModels: the page learns which models this
// server has ROMs for, each model found on its own.
func TestPageListsAvailableModels(t *testing.T) {
	cases := []struct {
		have []string
		want []string
	}{
		{[]string{"3477"}, []string{"3477"}},
		{[]string{"3486"}, []string{"3486"}},
		{[]string{"3477", "3486"}, []string{"3477", "3486"}},
		{nil, []string{}},
	}
	for _, c := range cases {
		dir := romDirWith(t, false, c.have...)
		got := pageModels(t, New(Config{Model: "3477", RomDir: dir}))
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("ROMs of %v: page offers %v, want %v", c.have, got, c.want)
		}
	}
}

// TestStartupModel: a server starts when only one model's ROMs exist;
// only an explicitly requested model must be there.
func TestStartupModel(t *testing.T) {
	only3477 := romDirWith(t, false, "3477")
	only3486 := romDirWith(t, false, "3486")
	none := romDirWith(t, false)
	cases := []struct {
		dir, model string
		explicit   bool
		want       string // "" = error
	}{
		{only3477, "3477", false, "3477"},
		{only3477, "3477", true, "3477"},
		{only3477, "3486", false, "3477"}, // default falls back
		{only3477, "3486", true, ""},      // -model 3486 needs its ROMs
		{only3486, "3486", true, "3486"},  // -model 3486 works alone
		{only3486, "3477", false, "3486"},
		{only3486, "3477", true, ""},
		{none, "3477", false, ""},
		{only3477, "3270", false, ""}, // unknown model
	}
	for _, c := range cases {
		got, where, err := StartupModel(c.dir, c.model, c.explicit)
		if c.want == "" {
			if err == nil {
				t.Errorf("%s explicit=%v in %s: got %s, want an error", c.model, c.explicit, c.dir, got)
			}
			continue
		}
		if err != nil || got != c.want || where != c.dir {
			t.Errorf("%s explicit=%v in %s: got %q %q %v, want %s", c.model, c.explicit,
				c.dir, got, where, err, c.want)
		}
	}
}

// dialWS opens the terminal WebSocket of srv.
func dialWS(t *testing.T, srv *Server) *websocket.Conn {
	t.Helper()
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(hs.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	return ws
}

// nextMsg reads messages until one of type typ arrives (screens, fonts
// and sounds of a running terminal are skipped) and returns it together
// with the last status text seen before it.
func nextMsg(t *testing.T, ws *websocket.Conn, typ string) (serverMsg, string) {
	t.Helper()
	ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	status := ""
	for {
		var m serverMsg
		if err := ws.ReadJSON(&m); err != nil {
			t.Fatalf("waiting for %q: %v", typ, err)
		}
		if m.Type == typ {
			return m, status
		}
		if m.Type == "status" {
			status = m.Text
		}
	}
}

// TestUnavailableModelReported: powering on a model without ROMs gives a
// short status text (no server paths) and a power message saying the
// terminal is off, instead of ending the session.
func TestUnavailableModelReported(t *testing.T) {
	ws := dialWS(t, New(Config{Model: "3477", RomDir: romDirWith(t, false)}))
	for _, mdl := range []string{"3486", "3477", "nonsense"} {
		if err := ws.WriteJSON(clientMsg{Type: "power", Model: mdl}); err != nil {
			t.Fatal(err)
		}
		m, status := nextMsg(t, ws, "power")
		if m.On || m.Model != "3477" {
			t.Errorf("power %s: got %+v, want off, model 3477", mdl, m)
		}
		if mdl == "nonsense" {
			if !strings.HasPrefix(status, "Unknown terminal model") {
				t.Errorf("power %s: status %q", mdl, status)
			}
		} else if status != "IBM "+mdl+" is not available: its ROMs are not installed" {
			t.Errorf("power %s: status %q", mdl, status)
		}
		if len(status) > 79 || strings.Contains(status, "/") {
			t.Errorf("power %s: status %q too long or shows a path", mdl, status)
		}
	}
}

// TestUnavailableModelKeepsTerminalOn: switching a running 3477 to a
// model this server lacks leaves the 3477 running, and the power message
// tells the page which model is still on.
func TestUnavailableModelKeepsTerminalOn(t *testing.T) {
	ws := dialWS(t, New(Config{Model: "3477", RomDir: romDirWith(t, true, "3477")}))
	if err := ws.WriteJSON(clientMsg{Type: "power", Model: "3477"}); err != nil {
		t.Fatal(err)
	}
	if m, status := nextMsg(t, ws, "power"); !m.On || m.Model != "3477" ||
		status != "IBM 3477 powered on" {
		t.Fatalf("power 3477: got %+v, status %q", m, status)
	}
	if err := ws.WriteJSON(clientMsg{Type: "power", Model: "3486"}); err != nil {
		t.Fatal(err)
	}
	if m, status := nextMsg(t, ws, "power"); !m.On || m.Model != "3477" ||
		!strings.Contains(status, "3486 is not available") {
		t.Fatalf("power 3486: got %+v, status %q", m, status)
	}
	// still a 3477: its 27x132 size is accepted (the connect fails on
	// the closed port 1, not on the size)
	if err := ws.WriteJSON(clientMsg{Type: "connect", Host: "localhost", Port: "1", Size: "27x132"}); err != nil {
		t.Fatal(err)
	}
	ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	for {
		var m serverMsg
		if err := ws.ReadJSON(&m); err != nil {
			t.Fatal(err)
		}
		if m.Type != "status" {
			continue
		}
		if strings.Contains(m.Text, "does not support") {
			t.Fatalf("the terminal is no longer a 3477: %q", m.Text)
		}
		if strings.HasPrefix(m.Text, "Connecting to") {
			break
		}
	}
}

// TestSwitchModelPerTab: one tab switches a running 3477 to a 3486, its
// monitors, and back, each loaded from its own ROMs; the session's model
// and monitor decide which screen sizes a host connection may use: 27x132
// on the 3477 and the 3487 monitors, not on the 3486 BA. Needs both dumps.
func TestSwitchModelPerTab(t *testing.T) {
	dir := romDirWith(t, true, "3477", "3486")
	ws := dialWS(t, New(Config{Model: "3477", RomDir: dir}))
	steps := []struct {
		model, monitor string
		wantMonitor    string // as resolved by the server
		wide           bool   // 27x132 accepted
	}{
		{"3477", "", "", true},
		{"3486", "", "color", true}, // the default monitor
		{"3486", "mono", "mono", true},
		{"3486", "3486", "3486", false},
		{"3477", "", "", true},
	}
	for _, st := range steps {
		if err := ws.WriteJSON(clientMsg{Type: "power", Model: st.model, Monitor: st.monitor}); err != nil {
			t.Fatal(err)
		}
		m, status := nextMsg(t, ws, "power")
		if !m.On || m.Model != st.model || m.Monitor != st.wantMonitor ||
			status != "IBM "+st.model+" powered on" {
			t.Fatalf("power %s/%s: got %+v, status %q", st.model, st.monitor, m, status)
		}
		if err := ws.WriteJSON(clientMsg{Type: "connect", Host: "localhost", Port: "1", Size: "27x132"}); err != nil {
			t.Fatal(err)
		}
		_, status = nextStatus(t, ws)
		want := "the IBM 3486 with a 3486 BA monitor does not support screen size 27x132"
		if st.wide {
			want = "Connecting to localhost:1 as IBM-3477-FC"
		}
		if status != want {
			t.Fatalf("27x132 on %s/%s: %q, want %q", st.model, st.wantMonitor, status, want)
		}
	}
	if err := ws.WriteJSON(clientMsg{Type: "poweroff"}); err != nil {
		t.Fatal(err)
	}
	if m, _ := nextMsg(t, ws, "power"); m.On || m.Model != "3477" || m.Monitor != "" {
		t.Fatalf("poweroff: got %+v", m)
	}
}

// nextStatus reads messages until a status arrives and returns it.
func nextStatus(t *testing.T, ws *websocket.Conn) (serverMsg, string) {
	t.Helper()
	ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	for {
		var m serverMsg
		if err := ws.ReadJSON(&m); err != nil {
			t.Fatalf("waiting for a status: %v", err)
		}
		if m.Type == "status" {
			return m, m.Text
		}
	}
}

// TestPageDefaultsMonitorsAndSizes: the page learns the monitor choices
// and the screen sizes of every display from the server's tables.
func TestPageDefaultsMonitorsAndSizes(t *testing.T) {
	rec := httptest.NewRecorder()
	New(Config{Model: "3477"}).Page(rec, httptest.NewRequest("GET", "/", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`"monitors":{"3486":["color","mono","3486"]}`,
		`"sizes":{"3477":["24x80","27x132"],"3486:3486":["24x80"],` +
			`"3486:color":["24x80","27x132"],"3486:mono":["24x80","27x132"]}`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page defaults lack %s", want)
		}
	}
	// every monitor has its sizes
	for model, mons := range monitorsByModel {
		for _, mon := range mons {
			if len(sizesByKey[sizeKey(model, mon)]) == 0 {
				t.Errorf("no sizes for %s", sizeKey(model, mon))
			}
		}
	}
}

// TestMonitorValidated: a monitor the model does not have is refused
// with a status text, like an unknown model, and nothing is switched on.
// The check comes before the ROMs are loaded, so empty files will do.
func TestMonitorValidated(t *testing.T) {
	ws := dialWS(t, New(Config{Model: "3477", RomDir: romDirWith(t, false, "3477", "3486")}))
	cases := []struct{ model, monitor, status string }{
		{"3486", "vga", `Unknown monitor "vga" for the IBM 3486`},
		{"3477", "color", `Unknown monitor "color" for the IBM 3477`}, // no choice
		{"3486", "COLOR", `Unknown monitor "COLOR" for the IBM 3486`},
	}
	for _, c := range cases {
		if err := ws.WriteJSON(clientMsg{Type: "power", Model: c.model, Monitor: c.monitor}); err != nil {
			t.Fatal(err)
		}
		m, status := nextMsg(t, ws, "power")
		if status != c.status || m.On || m.Model != "3477" || m.Monitor != "" {
			t.Errorf("power %s/%s: status %q, reply %+v", c.model, c.monitor, status, m)
		}
	}
	long := strings.Repeat("x", 200)
	if _, err := resolveMonitor("3486", long); err == nil || len(err.Error()) > 79 {
		t.Errorf("long monitor name: %v", err)
	}
}

// TestNoCursorShapeOn3477: the 3477 does not report its cursor shape,
// so its screens carry neither cursorBlock nor cursorBlink, nor colour.
func TestNoCursorShapeOn3477(t *testing.T) {
	ws := dialWS(t, New(Config{Model: "3477", RomDir: romDirWith(t, true, "3477")}))
	if err := ws.WriteJSON(clientMsg{Type: "power", Model: "3477"}); err != nil {
		t.Fatal(err)
	}
	ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	for screens := 0; screens < 3; {
		var f screenFields
		if err := ws.ReadJSON(&f); err != nil {
			t.Fatal(err)
		}
		if f.Type != "screen" {
			continue
		}
		screens++
		if f.CursorBlock != nil || f.CursorBlink != nil || f.Color != nil ||
			f.Colors != nil || f.Palette != nil {
			t.Fatalf("3477 screen with cursor shape or colour fields: %+v", f)
		}
	}
}

// screenFields is a screen message with the colour fields as sent, to
// see which of them are present.
type screenFields struct {
	Type        string           `json:"type"`
	Rows        int              `json:"rows"`
	Cols        int              `json:"cols"`
	Color       *bool            `json:"color"`
	Colors      *string          `json:"colors"`
	Palette     *json.RawMessage `json:"palette"`
	CursorBlock *bool            `json:"cursorBlock"`
	CursorBlink *bool            `json:"cursorBlink"`
}

// TestColourScreenFields: a 3486 with the colour monitor sends color,
// the per-cell colours (only when they change) and the palette (once
// per power-on); every screen carries the cursor shape. The 3486 BA
// monitor sends no colour fields. Needs IBM3486.bin.
func TestColourScreenFields(t *testing.T) {
	ws := dialWS(t, New(Config{Model: "3486", RomDir: romDirWith(t, true, "3486")}))
	if err := ws.WriteJSON(clientMsg{Type: "power", Model: "3486", Monitor: "color"}); err != nil {
		t.Fatal(err)
	}
	ws.SetReadDeadline(time.Now().Add(20 * time.Second))
	var screens, withColors, withPalette int
	var lastColors string
	for screens < 12 {
		var f screenFields
		if err := ws.ReadJSON(&f); err != nil {
			t.Fatalf("after %d screens: %v", screens, err)
		}
		if f.Type != "screen" {
			continue
		}
		screens++
		if f.Color == nil || !*f.Color {
			t.Fatalf("screen %d of a colour monitor without color", screens)
		}
		if f.CursorBlock == nil || f.CursorBlink == nil {
			t.Fatalf("screen %d lacks the cursor shape", screens)
		}
		if f.Palette != nil {
			withPalette++
			var pal [][]int
			if err := json.Unmarshal(*f.Palette, &pal); err != nil || len(pal) != 7 || len(pal[0]) != 3 {
				t.Fatalf("palette %s: %v", *f.Palette, err)
			}
		}
		if f.Colors != nil {
			withColors++
			data, err := base64.StdEncoding.DecodeString(*f.Colors)
			if err != nil || len(data) != f.Rows*f.Cols {
				t.Fatalf("colors: %d bytes for %dx%d, %v", len(data), f.Rows, f.Cols, err)
			}
			if *f.Colors == lastColors {
				t.Fatal("unchanged colors sent again")
			}
			lastColors = *f.Colors
		}
	}
	if withPalette != 1 {
		t.Errorf("palette sent %d times in %d screens, want once", withPalette, screens)
	}
	// "only when they change" is checked above (no repeat of the last)
	if withColors == 0 {
		t.Errorf("no colors in %d screens", screens)
	}

	// the 3486 BA: monochrome, no colour fields
	if err := ws.WriteJSON(clientMsg{Type: "power", Model: "3486", Monitor: "3486"}); err != nil {
		t.Fatal(err)
	}
	nextMsg(t, ws, "power")
	ws.SetReadDeadline(time.Now().Add(20 * time.Second))
	for screens = 0; screens < 4; {
		var f screenFields
		if err := ws.ReadJSON(&f); err != nil {
			t.Fatal(err)
		}
		if f.Type != "screen" {
			continue
		}
		screens++
		if f.Color != nil || f.Colors != nil || f.Palette != nil {
			t.Fatalf("3486 BA screen with colour fields: %+v", f)
		}
		if f.CursorBlock == nil || f.CursorBlink == nil {
			t.Fatal("3486 BA screen lacks the cursor shape")
		}
	}
}
