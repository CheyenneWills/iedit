// Writing to the processes the editor talks to -- language servers and
// macros -- without the editor ever waiting on them.
//
// A pipe holds only so much: a process that stops reading (busy, stuck,
// or written to faster than it reads) would make a plain write wait, and
// the editor with it, where not even PA1 can reach it.  A pipeWriter
// queues what is written and a goroutine of its own writes it to the
// pipe.  The queue is limited (pipeMax): past that the process is taken
// not to be reading any more, and writing fails.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package macro

import (
    "errors"
    "io"
    "sync"

    "iedit/internal/editor"
)

const pipeMax = 64 << 20 // bytes queued at most

var ErrNotReading = errors.New("the process is not reading what it is sent")

type pipeWriter struct {
    mu      sync.Mutex
    cond    *sync.Cond
    w       io.WriteCloser
    queue   [][]byte
    pending int
    closed  bool
    err     error
}

// NewPipeWriter starts writing to w.
func NewPipeWriter(w io.WriteCloser) *pipeWriter {
    p := &pipeWriter{w: w}
    p.cond = sync.NewCond(&p.mu)
    go p.run()
    return p
}

// Write queues b; it never waits.
func (p *pipeWriter) Write(b []byte) (int, error) {
    p.mu.Lock()
    defer p.mu.Unlock()
    if p.err != nil {
        return 0, p.err
    }
    if p.closed {
        return 0, io.ErrClosedPipe
    }
    if p.pending+len(b) > pipeMax {
        p.err = ErrNotReading
        return 0, p.err
    }
    p.queue = append(p.queue, append([]byte(nil), b...))
    p.pending += len(b)
    p.cond.Signal()
    return len(b), nil
}

// Close closes the pipe once what is queued has been written (or could
// not be: the process has ended).  It does not wait.
func (p *pipeWriter) Close() error {
    p.mu.Lock()
    p.closed = true
    p.cond.Signal()
    p.mu.Unlock()
    return nil
}

// run is the writer's goroutine: what is queued written to the process in
// order, until the writer is closed.
func (p *pipeWriter) run() {
    defer editor.CrashGuard()
    for {
        p.mu.Lock()
        for len(p.queue) == 0 && !p.closed {
            p.cond.Wait()
        }
        if len(p.queue) == 0 {
            p.mu.Unlock()
            p.w.Close()
            return
        }
        b := p.queue[0]
        p.queue[0] = nil // (not kept alive by the queue's array)
        p.queue = p.queue[1:]
        p.mu.Unlock()
        _, err := p.w.Write(b)
        p.mu.Lock()
        p.pending -= len(b)
        if err != nil {
            // (the process has ended: what is left cannot be written --
            // dropped, though the queue was already too long)
            if p.err == nil {
                p.err = err
            }
            p.queue = nil
            p.pending = 0
        }
        p.mu.Unlock()
    }
}
