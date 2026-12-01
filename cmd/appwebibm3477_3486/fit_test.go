package main

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestWrapLine: long lines are wrapped at spaces, or inside a long word,
// and no piece exceeds 79 columns; short lines are left alone.
func TestWrapLine(t *testing.T) {
	long := "2026/11/30 18:46:24 IBM 3486 not offered: IBM 3486 ROMs are not " +
		"built in and not found in [. /very/long/" + strings.Repeat("x", 150) + "]; use -romdir DIR"
	for _, line := range []string{"", "short", strings.Repeat("y", 79), strings.Repeat("z", 80), long} {
		pieces := wrapLine(line)
		joined := ""
		for i, p := range pieces {
			if n := utf8.RuneCountInString(p); n > 79 {
				t.Errorf("piece of %d columns: %q", n, p)
			}
			if i > 0 && !strings.HasPrefix(p, contIndent) {
				t.Errorf("continuation not indented: %q", p)
			}
			joined += strings.TrimPrefix(p, contIndent)
		}
		// nothing lost but the spaces at the breaks
		if strings.ReplaceAll(joined, " ", "") != strings.ReplaceAll(line, " ", "") {
			t.Errorf("text changed:\n%q\n%q", line, joined)
		}
		if utf8.RuneCountInString(line) <= 79 && len(pieces) != 1 {
			t.Errorf("short line split: %q", pieces)
		}
	}
}

// TestLineFitter: a written line comes out wrapped, newlines kept.
func TestLineFitter(t *testing.T) {
	var b bytes.Buffer
	f := &lineFitter{w: &b}
	in := "a " + strings.Repeat("b", 100) + "\n"
	if n, err := f.Write([]byte(in)); err != nil || n != len(in) {
		t.Fatalf("wrote %d, %v", n, err)
	}
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	if len(lines) != 2 || !strings.HasSuffix(b.String(), "\n") {
		t.Fatalf("got %q", b.String())
	}
	for _, l := range lines {
		if len(l) > 79 {
			t.Errorf("line of %d columns", len(l))
		}
	}
}
