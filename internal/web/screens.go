package web

import "sync"

// Screens and the socket writer.
//
// The machine publishes a screen only when it changed, so a screen that
// never reaches the page leaves it showing a stale picture until the
// next change, which on a static screen may never come. Screens are
// therefore not sent through the message queue, where a full queue
// would drop them, but through a one-place slot:
//
//	machine goroutine --put--> screenSlot (latest screen only)
//	                                |  ready (signal)
//	other messages ----> out ----> runWriter --write--> browser
//
// A newer screen replaces an unwritten older one (the page only needs
// the latest), and the writer sends the slot's screen as soon as the
// messages queued before it are written. So a screen is never lost,
// only superseded, and the machine never waits for a slow browser.

// screenSlot holds the latest screen message not yet written.
type screenSlot struct {
	mu    sync.Mutex
	msg   *serverMsg
	ready chan struct{} // holds one token while msg is set
}

func newScreenSlot() *screenSlot {
	return &screenSlot{ready: make(chan struct{}, 1)}
}

// put stores m as the screen to write next. When it replaces a screen
// that was never written, the colour data only that screen carried (the
// per-cell colours and the palette are sent only when they change) is
// carried over, so the page still gets it. Never blocks.
func (s *screenSlot) put(m serverMsg) {
	s.mu.Lock()
	if old := s.msg; old != nil && m.Color && old.Color {
		if m.Colors == "" {
			m.Colors = old.Colors
		}
		if m.Palette == nil {
			m.Palette = old.Palette
		}
	}
	s.msg = &m
	s.mu.Unlock()
	select {
	case s.ready <- struct{}{}:
	default: // already signalled
	}
}

// take returns the waiting screen and empties the slot.
func (s *screenSlot) take() (serverMsg, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.msg == nil {
		return serverMsg{}, false
	}
	m := *s.msg
	s.msg = nil
	return m, true
}

// clear drops a waiting screen (its machine was switched off).
func (s *screenSlot) clear() {
	s.mu.Lock()
	s.msg = nil
	s.mu.Unlock()
}

// runWriter writes the messages of out, in order, and the screens of
// slot, until out is closed or a write fails. A screen is written only
// after every message queued before it was signalled: the font a
// snapshot carries is queued before its screen is put, and the page must
// have the font first.
func runWriter(out <-chan serverMsg, slot *screenSlot, write func(serverMsg) error) {
	for {
		select {
		case m, ok := <-out:
			if !ok {
				return
			}
			if write(m) != nil {
				return
			}
		case <-slot.ready:
			// first what was queued before the screen was put: at most
			// what the queue holds now, so a steady stream of later
			// messages cannot hold the screen back
			for n := len(out); n > 0; n-- {
				m, ok := <-out
				if !ok {
					return
				}
				if write(m) != nil {
					return
				}
			}
			if m, ok := slot.take(); ok {
				if write(m) != nil {
					return
				}
			}
		}
	}
}
