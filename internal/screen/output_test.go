package screen_test

import (
    "fmt"
    "strings"
    "testing"
    "time"

    "iedit/internal/screen"
    "iedit/internal/testkit"
)

// show is a line of output as text, with [attr|text] for colored runs.
func show(l screen.OutLine) string {
    var b strings.Builder
    for i := 0; i < len(l.Text); {
        k := i
        for k < len(l.Text) && l.Attrs[k] == l.Attrs[i] {
            k++
        }
        if l.Attrs[i] != "" {
            fmt.Fprintf(&b, "[%s|%s]", l.Attrs[i], string(l.Text[i:k]))
        } else {
            b.WriteString(string(l.Text[i:k]))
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
        p := &screen.OutParser{}
        p.Feed([]byte(c.in))
        testkit.Check(t, fmt.Sprintf("%q", c.in), len(p.Done) > 0 && show(p.Done[0]) == c.want, true)
        if len(p.Done) > 0 && show(p.Done[0]) != c.want {
            t.Logf("got %q", show(p.Done[0]))
        }
    }
    // split between reads: an escape, a UTF-8 character
    p := &screen.OutParser{}
    for _, piece := range []string{"\x1b[3", "1mr\xc3", "\xa9d\x1b", "[0m.\n"} {
        p.Feed([]byte(piece))
    }
    testkit.Check(t, "split between reads", show(p.Done[0]), "[31|réd].")
    // the line being written, before its newline
    p = &screen.OutParser{}
    p.Feed([]byte("50%"))
    testkit.Check(t, "partial", show(*p.Snapshot()), "50%")
    p.Feed([]byte("\r99%"))
    testkit.Check(t, "partial overwritten", show(*p.Snapshot()), "99%")
    p.Finish()
    testkit.Check(t, "finished", len(p.Done), 1)
}

// An escape sequence that never ends is dropped (its ESC and the byte
// after it), not waited on forever; ESC [ n G goes no further than
// outMaxCol.
func TestOutParserUnended(t *testing.T) {
    done := make(chan string, 1)
    go func() {
        p := &screen.OutParser{}
        p.Feed([]byte("\x1b[" + strings.Repeat("1", 100) + "\n"))
        p.Feed([]byte("\x1b]" + strings.Repeat("x", 5000) + "\n"))
        r := ""
        for _, l := range p.Done {
            r += fmt.Sprint(len(l.Text), " ")
        }
        done <- r
    }()
    select {
    case r := <-done:
        testkit.Check(t, "unended CSI, OSC: the rest is text", r, "100 5000 ")
    case <-time.After(2 * time.Second):
        t.Fatal("feed did not finish")
    }
    p := &screen.OutParser{}
    p.Feed([]byte("\x1b[999999999Gx\n"))
    testkit.Check(t, "ESC [ n G capped", len(p.Done[0].Text), screen.OutMaxCol)
}
