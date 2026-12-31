package editor_test

import (
    "os"
    "testing"

    "iedit/internal/editor"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// Setting a journal aside never writes over another kept one (a slot
// taken meanwhile is skipped), and a journal opened to write is the one
// at its path still, not one set aside between the open and the lock.
func TestJournalSetAsideSafe(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    j := &editor.JInfo{Path: d + "/abc"}
    testkit.WriteFile(t, j.Path, "IEDIT JOURNAL 1\nnew\n")
    os.MkdirAll(d+"/recover", 0o700)
    testkit.WriteFile(t, d+"/recover/abc", "older\n")
    testkit.Check(t, "set aside", editor.JournalSetAside(j), "")
    b1, _ := os.ReadFile(d + "/recover/abc")
    b2, _ := os.ReadFile(d + "/recover/abc.2")
    testkit.Check(t, "the older one kept, this one beside it", string(b1)+"|"+string(b2), "older\n|IEDIT JOURNAL 1\nnew\n")
    testkit.Check(t, "nothing at the path", utils.FileExists(j.Path), false)
    f, _ := os.Open(d + "/recover/abc")
    defer f.Close()
    testkit.Check(t, "an open file is the path's", editor.JournalStill(f, d+"/recover/abc"), true)
    os.Rename(d+"/recover/abc", d+"/moved")
    testkit.Check(t, "... not once it has moved", editor.JournalStill(f, d+"/recover/abc"), false)
    g, err := editor.JournalOpenLocked(d + "/live")
    testkit.Check(t, "opened locked", err == nil && g != nil, true)
    h, err := editor.JournalOpenLocked(d + "/live")
    testkit.Check(t, "... a second time: another has it", err == nil && h == nil, true)
    g.Close()
}
