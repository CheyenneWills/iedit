package commands_test

import (
    "os"
    "path/filepath"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/tables"
)

func TestClipLines(t *testing.T) {
    commands.Clipboard = &commands.Clip{Kind: "BOX", Lines: []string{"bc", "hi"}}
    for _, c := range []struct{ s, kind, lines string }{
        {"bc\nhi", "BOX", "bc|hi"},    // (what the editor copied)
        {"bc\nhi\n", "BOX", "bc|hi"},  // (a program adds a new line)
        {"a\nb\n", "LINE", "a|b"},     // (ends with a new line: lines)
        {"a\r\nb\r\n", "LINE", "a|b"}, // (CR LF)
        {"word", "STREAM", "word"},    // (else a stream)
        {"a\nb", "STREAM", "a|b"},
    } {
        k, l := commands.ClipLines(c.s)
        if k != c.kind || strings.Join(l, "|") != c.lines {
            t.Errorf("clipLines(%q) = %s %q, want %s %q", c.s, k, l, c.kind, c.lines)
        }
    }
    commands.Clipboard = nil
}

// Through programs SET CLIPBOARD COMMAND names; the modes.
func TestClipModes(t *testing.T) {
    tables.Init()
    defer func() {
        commands.ClipMode, commands.ClipCopyCmd, commands.ClipPasteCmd, commands.Clipboard = "AUTO", "", "", nil
    }()
    f := filepath.Join(t.TempDir(), "clip")
    v := &editor.View{Fd: &editor.FData{}}
    if _, ok := commands.SetClipboard(v, "command |cat > "+f+"|cat "+f+"|"); !ok {
        t.Fatalf("SET CLIPBOARD COMMAND: %v", v.Msgs)
    }
    if m, ok := commands.ClipPut("LINE", []string{"x", "y"}); !ok {
        t.Fatalf("clipPut: %s", m)
    }
    if b, _ := os.ReadFile(f); string(b) != "x\ny" {
        t.Errorf("handed on: %q", b)
    }
    os.WriteFile(f, []byte("other\n"), 0644)
    if k, l, why, ok := commands.ClipTake(); !ok || k != "LINE" || strings.Join(l, "|") != "other" {
        t.Errorf("clipTake: %s %q %s %v", k, l, why, ok)
    }
    // INTERNAL: the editor's own, the program not used
    commands.SetClipboard(v, "internal")
    commands.ClipPut("STREAM", []string{"own"})
    if b, _ := os.ReadFile(f); string(b) != "other\n" {
        t.Errorf("INTERNAL handed on: %q", b)
    }
    if k, l, _, ok := commands.ClipTake(); !ok || k != "STREAM" || l[0] != "own" {
        t.Errorf("INTERNAL take: %s %q", k, l)
    }
    // SYSTEM with a program that fails: an error
    commands.SetClipboard(v, "system")
    commands.SetClipboard(v, "command |false|false|")
    if _, ok := commands.ClipPut("LINE", []string{"z"}); ok {
        t.Error("SYSTEM: a failing program not reported")
    }
    if _, _, _, ok := commands.ClipTake(); ok {
        t.Error("SYSTEM: a failing paste not reported")
    }
    // AUTO with it: the editor's own
    commands.SetClipboard(v, "auto")
    if k, l, _, ok := commands.ClipTake(); !ok || l[0] != "z" || k != "LINE" {
        t.Errorf("AUTO fallback: %s %q %v", k, l, ok)
    }
    for _, bad := range []string{"command |x|", "command |x||y|", "sideways", "auto x"} {
        if _, ok := commands.SetClipboard(v, bad); ok {
            t.Errorf("SET CLIPBOARD %s taken", bad)
        }
    }
}

func TestOsc52Seq(t *testing.T) {
    plain := "\x1b]52;c;aGk=\x07"
    if got := commands.Osc52Seq("hi", false, false); got != plain {
        t.Errorf("plain: %q", got)
    }
    if got := commands.Osc52Seq("hi", true, false); got != plain+"\x1bPtmux;\x1b\x1b]52;c;aGk=\x07\x1b\\" {
        t.Errorf("tmux: %q", got)
    }
    if got := commands.Osc52Seq("hi", false, true); got != "\x1bP"+plain+"\x1b\\" {
        t.Errorf("screen: %q", got)
    }
    // screen: in pieces, which put together are the sequence
    long := strings.Repeat("x", 3000)
    got := commands.Osc52Seq(long, false, true)
    pieces := strings.Split(strings.TrimSuffix(strings.TrimPrefix(got, "\x1bP"), "\x1b\\"), "\x1b\\\x1bP")
    if len(pieces) < 2 || strings.Join(pieces, "") != commands.Osc52Seq(long, false, false) {
        t.Errorf("screen pieces: %d", len(pieces))
    }
    for _, p := range pieces {
        if len(p) > 760 {
            t.Errorf("a piece of %d", len(p))
        }
    }
}
