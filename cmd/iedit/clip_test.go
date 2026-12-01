package main

import (
    "os"
    "path/filepath"
    "strings"
    "testing"
)

func TestClipLines(t *testing.T) {
    clipboard = &Clip{"BOX", []string{"bc", "hi"}}
    for _, c := range []struct{ s, kind, lines string }{
        {"bc\nhi", "BOX", "bc|hi"},    // (what the editor copied)
        {"bc\nhi\n", "BOX", "bc|hi"},  // (a program adds a new line)
        {"a\nb\n", "LINE", "a|b"},     // (ends with a new line: lines)
        {"a\r\nb\r\n", "LINE", "a|b"}, // (CR LF)
        {"word", "STREAM", "word"},    // (else a stream)
        {"a\nb", "STREAM", "a|b"},
    } {
        k, l := clipLines(c.s)
        if k != c.kind || strings.Join(l, "|") != c.lines {
            t.Errorf("clipLines(%q) = %s %q, want %s %q", c.s, k, l, c.kind, c.lines)
        }
    }
    clipboard = nil
}

// Through programs SET CLIPBOARD COMMAND names; the modes.
func TestClipModes(t *testing.T) {
    edInit()
    defer func() { clipMode, clipCopyCmd, clipPasteCmd, clipboard = "AUTO", "", "", nil }()
    f := filepath.Join(t.TempDir(), "clip")
    v := &View{fd: &FData{}}
    if _, ok := setClipboard(v, "command |cat > "+f+"|cat "+f+"|"); !ok {
        t.Fatalf("SET CLIPBOARD COMMAND: %v", v.msgs)
    }
    if m, ok := clipPut("LINE", []string{"x", "y"}); !ok {
        t.Fatalf("clipPut: %s", m)
    }
    if b, _ := os.ReadFile(f); string(b) != "x\ny" {
        t.Errorf("handed on: %q", b)
    }
    os.WriteFile(f, []byte("other\n"), 0644)
    if k, l, why, ok := clipTake(); !ok || k != "LINE" || strings.Join(l, "|") != "other" {
        t.Errorf("clipTake: %s %q %s %v", k, l, why, ok)
    }
    // INTERNAL: the editor's own, the program not used
    setClipboard(v, "internal")
    clipPut("STREAM", []string{"own"})
    if b, _ := os.ReadFile(f); string(b) != "other\n" {
        t.Errorf("INTERNAL handed on: %q", b)
    }
    if k, l, _, ok := clipTake(); !ok || k != "STREAM" || l[0] != "own" {
        t.Errorf("INTERNAL take: %s %q", k, l)
    }
    // SYSTEM with a program that fails: an error
    setClipboard(v, "system")
    setClipboard(v, "command |false|false|")
    if _, ok := clipPut("LINE", []string{"z"}); ok {
        t.Error("SYSTEM: a failing program not reported")
    }
    if _, _, _, ok := clipTake(); ok {
        t.Error("SYSTEM: a failing paste not reported")
    }
    // AUTO with it: the editor's own
    setClipboard(v, "auto")
    if k, l, _, ok := clipTake(); !ok || l[0] != "z" || k != "LINE" {
        t.Errorf("AUTO fallback: %s %q %v", k, l, ok)
    }
    for _, bad := range []string{"command |x|", "command |x||y|", "sideways", "auto x"} {
        if _, ok := setClipboard(v, bad); ok {
            t.Errorf("SET CLIPBOARD %s taken", bad)
        }
    }
}

func TestOsc52Seq(t *testing.T) {
    plain := "\x1b]52;c;aGk=\x07"
    if got := osc52Seq("hi", false, false); got != plain {
        t.Errorf("plain: %q", got)
    }
    if got := osc52Seq("hi", true, false); got != plain+"\x1bPtmux;\x1b\x1b]52;c;aGk=\x07\x1b\\" {
        t.Errorf("tmux: %q", got)
    }
    if got := osc52Seq("hi", false, true); got != "\x1bP"+plain+"\x1b\\" {
        t.Errorf("screen: %q", got)
    }
    // screen: in pieces, which put together are the sequence
    long := strings.Repeat("x", 3000)
    got := osc52Seq(long, false, true)
    pieces := strings.Split(strings.TrimSuffix(strings.TrimPrefix(got, "\x1bP"), "\x1b\\"), "\x1b\\\x1bP")
    if len(pieces) < 2 || strings.Join(pieces, "") != osc52Seq(long, false, false) {
        t.Errorf("screen pieces: %d", len(pieces))
    }
    for _, p := range pieces {
        if len(p) > 760 {
            t.Errorf("a piece of %d", len(p))
        }
    }
}
