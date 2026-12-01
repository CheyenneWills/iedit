package main

import (
    "os"
    "testing"
    "time"
)

// diskNews (asked every DISK_POLL while waiting for a key, for changes
// the watching does not see): a change on disk is news until diskCheck
// has said it, and only once.
func TestDiskNews(t *testing.T) {
    ut(t)
    t.Chdir(t.TempDir())
    os.WriteFile("f.txt", []byte("one\n"), 0o644)
    v := loadFile("f.txt", false)
    ring = []*View{v}
    check(t, "nothing changed", diskNews(), false)
    later := time.Now().Add(2 * time.Second)
    os.WriteFile("f.txt", []byte("one\ntwo\n"), 0o644)
    os.Chtimes("f.txt", later, later)
    check(t, "changed on disk", diskNews(), true)
    v.msgs = nil
    diskCheck()
    check(t, "said", msgOf(v), "'f.txt' has changed on disk: RELOAD reads it again")
    check(t, "not news once said", diskNews(), false)
    os.Remove("f.txt")
    check(t, "removed", diskNews(), true)
}
