package web

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// recorder is a write function for runWriter that records the messages
// and can be held, like a browser that stopped reading for a while.
type recorder struct {
	mu   sync.Mutex
	got  []serverMsg
	gate chan struct{} // writes wait until it is closed
	seen chan struct{} // one token per write
}

func newRecorder() *recorder {
	return &recorder{gate: make(chan struct{}), seen: make(chan struct{}, 64)}
}

func (r *recorder) write(m serverMsg) error {
	<-r.gate
	r.mu.Lock()
	r.got = append(r.got, m)
	r.mu.Unlock()
	r.seen <- struct{}{}
	return nil
}

// waitFor waits until n messages were written and returns them.
func (r *recorder) waitFor(t *testing.T, n int) []serverMsg {
	t.Helper()
	for {
		r.mu.Lock()
		if len(r.got) >= n {
			got := append([]serverMsg(nil), r.got...)
			r.mu.Unlock()
			return got
		}
		r.mu.Unlock()
		select {
		case <-r.seen:
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d of %d messages written", len(r.got), n)
		}
	}
}

// TestStaticScreenNotLost: with the queue full of other messages (fonts,
// statuses, print jobs) and the browser not reading, a screen that is
// published once and never again (a static screen) still reaches the
// page, after the messages queued before it.
func TestStaticScreenNotLost(t *testing.T) {
	out := make(chan serverMsg, 8)
	slot := newScreenSlot()
	rec := newRecorder()
	finished := make(chan struct{})
	go func() {
		runWriter(out, slot, rec.write)
		close(finished)
	}()
	// the writer is stuck in its first write; the queue then fills up
	for i := 0; i < 9; i++ {
		out <- serverMsg{Type: "status", Text: "busy"}
	}
	// the screen the old lossy send would have dropped: queue full
	slot.put(serverMsg{Type: "screen", Rows: 24, Cols: 80, Cells: "static"})
	close(rec.gate) // the browser reads again
	got := rec.waitFor(t, 10)
	for i, m := range got[:9] {
		if m.Type != "status" {
			t.Fatalf("message %d is %q: the screen overtook the queue", i, m.Type)
		}
	}
	if got[9].Type != "screen" || got[9].Cells != "static" {
		t.Fatalf("static screen not delivered: %+v", got[9])
	}
	close(out)
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("writer did not end when the queue closed")
	}
}

// TestReplacedScreenKeepsColours: a newer screen replaces an unwritten
// one, but the per-cell colours and the palette only the replaced one
// carried (they are sent only on change) are carried over.
func TestReplacedScreenKeepsColours(t *testing.T) {
	slot := newScreenSlot()
	pal := &[7][3]uint8{{1, 2, 3}}
	slot.put(serverMsg{Type: "screen", Color: true, Colors: "C1", Palette: pal, Cells: "a"})
	slot.put(serverMsg{Type: "screen", Color: true, Cells: "b"})
	m, ok := slot.take()
	if !ok || m.Cells != "b" || m.Colors != "C1" || m.Palette != pal {
		t.Fatalf("got %+v", m)
	}
	if _, ok := slot.take(); ok {
		t.Fatal("slot not empty after take")
	}
	// newer colours win; a monochrome screen takes none over
	slot.put(serverMsg{Type: "screen", Color: true, Colors: "C1"})
	slot.put(serverMsg{Type: "screen", Color: true, Colors: "C2"})
	if m, _ := slot.take(); m.Colors != "C2" {
		t.Fatalf("got colours %q, want C2", m.Colors)
	}
	slot.put(serverMsg{Type: "screen", Color: true, Colors: "C1", Palette: pal})
	slot.put(serverMsg{Type: "screen"})
	if m, _ := slot.take(); m.Colors != "" || m.Palette != nil {
		t.Fatalf("mono screen got colour data: %+v", m)
	}
	// clear drops a waiting screen
	slot.put(serverMsg{Type: "screen"})
	slot.clear()
	if _, ok := slot.take(); ok {
		t.Fatal("screen still there after clear")
	}
}

// TestWriterEndsOnWriteError: a failed write ends the writer, even with
// a screen waiting (the socket is gone).
func TestWriterEndsOnWriteError(t *testing.T) {
	out := make(chan serverMsg, 8)
	slot := newScreenSlot()
	slot.put(serverMsg{Type: "screen"})
	finished := make(chan struct{})
	go func() {
		runWriter(out, slot, func(serverMsg) error { return errGone })
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("writer still running after a failed write")
	}
}

// errGone is the write error of a closed socket.
var errGone = errors.New("socket gone")
