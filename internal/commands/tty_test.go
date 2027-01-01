package commands_test

// The terminal reader's pause (SHELL): it must always come back, however
// the reader is placed when it is asked.

import (
    "os"
    "testing"
    "time"

    "golang.org/x/sys/unix"

    "iedit/internal/screen"
)

func TestTtyPause(t *testing.T) {
    if screen.TtyStarted {
        t.Skip("the reader is running already")
    }
    // standard input a pipe of the test's own (put back afterward)
    saved, err := unix.Dup(0)
    if err != nil {
        t.Skip("cannot save standard input")
    }
    r, w, err := os.Pipe()
    if err != nil {
        t.Fatal(err)
    }
    unix.Dup2(int(r.Fd()), 0)
    t.Cleanup(func() { unix.Dup2(saved, 0); unix.Close(saved); w.Close(); r.Close() })
    screen.TtyStart()
    within := func(what string, f func()) {
        t.Helper()
        done := make(chan struct{})
        go func() { f(); close(done) }()
        select {
        case <-done:
        case <-time.After(3 * time.Second):
            t.Fatalf("%s did not come back", what)
        }
    }
    for i := 0; i < 3000; i++ {
        within("ttyPause", screen.TtyPause)
        within("ttyResume", screen.TtyResume)
    }
    // typed ahead past what the reader can hand over: still pauses
    w.Write(make([]byte, 5000))
    time.Sleep(100 * time.Millisecond)
    within("ttyPause with the reader's buffer full", screen.TtyPause)
    within("ttyResume", screen.TtyResume)
    n := 0
    for n < 5000 {
        select {
        case <-screen.TtyIn:
            n++
        case <-time.After(3 * time.Second):
            t.Fatalf("only %d of 5000 bytes came", n)
        }
    }
    // the input ended: a pause does not wait for a reader that is gone
    w.Close()
    time.Sleep(100 * time.Millisecond)
    within("ttyPause after the input ended", screen.TtyPause)
    within("ttyResume after the input ended", screen.TtyResume)
}
