package main

import (
    "fmt"
    "strings"
    "testing"
)

// show is a line of output as text, with [attr|text] for colored runs.
func show(l outLine) string {
    var b strings.Builder
    for i := 0; i < len(l.text); {
        k := i
        for k < len(l.text) && l.attrs[k] == l.attrs[i] {
            k++
        }
        if l.attrs[i] != "" {
            fmt.Fprintf(&b, "[%s|%s]", l.attrs[i], string(l.text[i:k]))
        } else {
            b.WriteString(string(l.text[i:k]))
        }
        i = k
    }
    return b.String()
}

// What a command writes made lines of, as a terminal would show them:
// SGR colors kept (16, 256, RGB, bold ...), a carriage return going back
// to the line's start, ESC [ K and ESC [ n G, a tab to the next of every
// 8 columns, backspace; other escapes (OSC, cursor movement) left out;
// a character or escape split between reads put together.
func TestOutParser(t *testing.T) {
    for _, c := range []struct{ in, want string }{
        {"plain\n", "plain"},
        {"\x1b[31mred\x1b[0m x\n", "[31|red] x"},
        {"\x1b[1;32mbold\x1b[22m green\x1b[m\n", "[1;32|bold][32| green]"},
        {"\x1b[38;5;208mo\x1b[48;2;1;2;3mb\x1b[39;49mn\n", "[38;5;208|o][38;5;208;48;2;1;2;3|b]n"},
        {"\x1b[4;7mu\x1b[24mr\x1b[27mx\n", "[4;7|u][7|r]x"},
        {"step 1\rstep 2 of 2\n", "step 2 of 2"},
        {"abcdef\r12\x1b[K\n", "12"},
        {"ab\bX\n", "aX"},
        {"a\tb\n", "a       b"},
        {"\x1b]0;title\x07x\x1b]8;;http://x\x1b\\y\n", "xy"},
        {"a\x1b[2Ab\x1b[5Gc\n", "ab  c"},
        {"\x1b[2Kgone\r\x1b[2Kkept\n", "kept"},
        {"héllo\n", "héllo"},
    } {
        p := &outParser{}
        p.feed([]byte(c.in))
        check(t, fmt.Sprintf("%q", c.in), len(p.done) > 0 && show(p.done[0]) == c.want, true)
        if len(p.done) > 0 && show(p.done[0]) != c.want {
            t.Logf("got %q", show(p.done[0]))
        }
    }
    // split between reads: an escape, a UTF-8 character
    p := &outParser{}
    for _, piece := range []string{"\x1b[3", "1mr\xc3", "\xa9d\x1b", "[0m.\n"} {
        p.feed([]byte(piece))
    }
    check(t, "split between reads", show(p.done[0]), "[31|réd].")
    // the line being written, before its newline
    p = &outParser{}
    p.feed([]byte("50%"))
    check(t, "partial", show(*p.snapshot()), "50%")
    p.feed([]byte("\r99%"))
    check(t, "partial overwritten", show(*p.snapshot()), "99%")
    p.finish()
    check(t, "finished", len(p.done), 1)
}
