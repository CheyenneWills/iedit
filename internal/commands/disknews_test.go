package commands_test

import (
    "os"
    "testing"
    "time"

    "iedit/internal/editor"
    "iedit/internal/testkit"
)

// diskNews (asked every DISK_POLL while waiting for a key, for changes
// the watching does not see): a change on disk is news until diskCheck
// has said it, and only once.
func TestDiskNews(t *testing.T) {
    testkit.Ut(t)
    t.Chdir(t.TempDir())
    os.WriteFile("f.txt", []byte("one\n"), 0o644)
    v := editor.LoadFile("f.txt", false)
    editor.Ring = []*editor.View{v}
    testkit.Check(t, "nothing changed", editor.DiskNews(), false)
    later := time.Now().Add(2 * time.Second)
    os.WriteFile("f.txt", []byte("one\ntwo\n"), 0o644)
    os.Chtimes("f.txt", later, later)
    testkit.Check(t, "changed on disk", editor.DiskNews(), true)
    v.Msgs = nil
    editor.DiskCheck()
    testkit.Check(t, "said", testkit.MsgOf(v), "'f.txt' has changed on disk: RELOAD reads it again")
    testkit.Check(t, "not news once said", editor.DiskNews(), false)
    os.Remove("f.txt")
    testkit.Check(t, "removed", editor.DiskNews(), true)
}
