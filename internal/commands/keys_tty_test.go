package commands_test

import (
    "testing"
    "time"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
)

// keysFrom: the terminal's bytes come from the test (fed), for keys read
// with readkeyTty.
func keysFrom(t *testing.T) chan byte {
    old, oldBuf := screen.TtyIn, screen.TtyBuf
    ch := make(chan byte, 64)
    screen.TtyIn, screen.TtyBuf = ch, nil
    screen.KeysTable()
    t.Cleanup(func() { screen.TtyIn, screen.TtyBuf = old, oldBuf })
    return ch
}

func feed(ch chan byte, s string) {
    for i := 0; i < len(s); i++ {
        ch <- s[i]
    }
}

// A change seen outside the editor in the middle of an escape sequence
// does not break it off; ESC O and ESC [ alone are Alt keys.
func TestKeysEscapes(t *testing.T) {
    testkit.Ut(t)
    ch := keysFrom(t)
    feed(ch, "\x1b[")
    go func() {
        editor.FsWakeUp()
        time.Sleep(10 * time.Millisecond)
        feed(ch, "A")
    }()
    testkit.Check(t, "an arrow key, a file change in the middle", screen.ReadkeyTty(), "UP")
    for len(editor.Watcher.Wake) > 0 {
        <-editor.Watcher.Wake
    }
    feed(ch, "\x1bO")
    testkit.Check(t, "ESC O alone", screen.ReadkeyTty(), "A-O")
    feed(ch, "\x1b[")
    testkit.Check(t, "ESC [ alone", screen.ReadkeyTty(), "A-[")
    feed(ch, "\x1bOA")
    testkit.Check(t, "ESC O A still the up arrow", screen.ReadkeyTty(), "UP")
}
