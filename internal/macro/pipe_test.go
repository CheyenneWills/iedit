package macro_test

import (
    "bytes"
    "errors"
    "io"
    "os"
    "testing"
    "time"

    "iedit/internal/macro"
    "iedit/internal/utils"
)

// With nobody reading, writes do not wait; past pipeMax they fail.
func TestPipeWriterDoesNotBlock(t *testing.T) {
    r, w, err := os.Pipe()
    if err != nil {
        t.Fatal(err)
    }
    defer r.Close()
    p := macro.NewPipeWriter(w)
    chunk := make([]byte, 1<<20)
    done := make(chan error)
    go func() {
        var err error
        for i := 0; i < 80 && err == nil; i++ {
            _, err = p.Write(chunk)
        }
        done <- err
    }()
    select {
    case err := <-done:
        if !errors.Is(err, macro.ErrNotReading) {
            t.Errorf("past the limit: %v, want errNotReading", err)
        }
    case <-time.After(5 * time.Second):
        t.Fatal("Write waited for the reader")
    }
    p.Close()
}

// What is written arrives in order, and Close ends it.
func TestPipeWriterInOrder(t *testing.T) {
    r, w, err := os.Pipe()
    if err != nil {
        t.Fatal(err)
    }
    p := macro.NewPipeWriter(w)
    var want bytes.Buffer
    for i := 0; i < 1000; i++ {
        s := []byte("line " + utils.Itoa(i) + "\n")
        want.Write(s)
        p.Write(s)
    }
    p.Close()
    got, err := io.ReadAll(r)
    if err != nil {
        t.Fatal(err)
    }
    if !bytes.Equal(got, want.Bytes()) {
        t.Errorf("got %d bytes, want %d", len(got), want.Len())
    }
}
