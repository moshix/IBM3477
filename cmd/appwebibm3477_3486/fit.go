package main

// Every line the launcher prints must fit in 79 columns (the width of the
// terminals it emulates, and the project rule for console output). Most
// lines are short by design; lineFitter is the safety net for the ones
// that carry something of unbounded length, such as a ROM directory, an
// error with a path, or a log line of the shared web package.

import (
	"io"
	"strings"
)

// maxColumns is the widest line printed.
const maxColumns = 79

// contIndent starts each continuation line of a wrapped line.
const contIndent = "    "

// lineFitter wraps every line written through it to maxColumns. A write
// is treated as whole lines: log and fmt.Fprintln write one line per
// call, so no line is split across writes.
type lineFitter struct {
	w io.Writer
}

func (f *lineFitter) Write(p []byte) (int, error) {
	text := string(p)
	trailingNL := strings.HasSuffix(text, "\n")
	text = strings.TrimSuffix(text, "\n")
	var b strings.Builder
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strings.Join(wrapLine(line), "\n"))
	}
	if trailingNL {
		b.WriteByte('\n')
	}
	if _, err := io.WriteString(f.w, b.String()); err != nil {
		return 0, err
	}
	// the caller's bytes were all consumed, even if more were written
	return len(p), nil
}

// wrapLine splits line into pieces of at most maxColumns runes. A piece
// breaks at the last space that leaves at least half the width filled,
// otherwise (a long path or token) in the middle of the word. The pieces
// after the first are indented by contIndent, which counts towards their
// width.
func wrapLine(line string) []string {
	r := []rune(line)
	var out []string
	prefix := ""
	for len(prefix)+len(r) > maxColumns {
		room := maxColumns - len(prefix)
		cut := room // hard break by default
		for i := room; i >= room/2; i-- {
			if r[i] == ' ' {
				cut = i
				break
			}
		}
		out = append(out, prefix+strings.TrimRight(string(r[:cut]), " "))
		// the space at the break is dropped, not carried over
		r = []rune(strings.TrimLeft(string(r[cut:]), " "))
		prefix = contIndent
	}
	return append(out, prefix+string(r))
}
