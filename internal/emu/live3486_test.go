package emu

import (
	"os"
	"strings"
	"testing"
	"time"

	"ibm3486/internal/tn5250"
)

// TestLive3486Host connects a 3486 terminal (default monitor) through the
// workstation controller to a real TN5250 host and logs the screen the
// firmware shows. Set IBM3486_LIVE_HOST=host:port to run it.
func TestLive3486Host(t *testing.T) {
	addr := os.Getenv("IBM3486_LIVE_HOST")
	if addr == "" {
		t.Skip("set IBM3486_LIVE_HOST=host:port")
	}
	host, port, _ := strings.Cut(addr, ":")
	m := boot3486Machine(t, "")
	cl := tn5250.NewClient("3179-2", "37")
	if err := cl.Connect(host, port, false); err != nil {
		t.Fatal(err)
	}
	defer cl.Disconnect()
	go cl.Run()
	m.attach(cl)
	const ms = cpuHz / 1000
	// emulate about 1 ms per 1 ms of wall time, for 10 s
	for start := time.Now(); time.Since(start) < 10*time.Second; {
		m.run(ms)
		time.Sleep(time.Millisecond)
	}
	s := newPublisher().check(m, time.Now())
	if s == nil {
		t.Fatal("no snapshot")
	}
	for r, l := range s.Text {
		// cut to 75 characters: with the log prefix "NN|" the line stays
		// within 79 columns
		if rs := []rune(strings.TrimRight(l, " ")); len(rs) > 75 {
			l = string(rs[:75])
		} else {
			l = string(rs)
		}
		t.Logf("%2d|%s", r, l)
	}
	if strings.TrimSpace(strings.Join(s.Text[:s.Rows-1], "")) == "" {
		t.Fatal("the host screen did not arrive")
	}
}
