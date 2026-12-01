package main

import (
    "testing"
    "time"
)

// keysFrom: the terminal's bytes come from the test (fed), for keys read
// with readkeyTty.
func keysFrom(t *testing.T) chan byte {
    old, oldBuf := ttyIn, ttyBuf
    ch := make(chan byte, 64)
    ttyIn, ttyBuf = ch, nil
    keysTable()
    t.Cleanup(func() { ttyIn, ttyBuf = old, oldBuf })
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
    ut(t)
    ch := keysFrom(t)
    feed(ch, "\x1b[")
    go func() {
        fsWakeUp()
        time.Sleep(10 * time.Millisecond)
        feed(ch, "A")
    }()
    check(t, "an arrow key, a file change in the middle", readkeyTty(), "UP")
    for len(watcher.wake) > 0 {
        <-watcher.wake
    }
    feed(ch, "\x1bO")
    check(t, "ESC O alone", readkeyTty(), "A-O")
    feed(ch, "\x1b[")
    check(t, "ESC [ alone", readkeyTty(), "A-[")
    feed(ch, "\x1bOA")
    check(t, "ESC O A still the up arrow", readkeyTty(), "UP")
}
