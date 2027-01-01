package editor_test

import (
    "os"
    "path/filepath"
    "testing"

    "iedit/internal/editor"
    "iedit/internal/tables"
)

// A changed file with no journal is written to the emergency directory;
// one whose journal keeps its changes is not.
func TestEmergencyCopy(t *testing.T) {
    state := t.TempDir()
    t.Setenv("XDG_STATE_HOME", state)
    dir := t.TempDir()
    name := filepath.Join(dir, "f.txt")
    if err := os.WriteFile(name, []byte("one\ntwo\n"), 0644); err != nil {
        t.Fatal(err)
    }
    tables.Init()
    v := editor.LoadFile(name, false)
    if v == nil {
        t.Fatal("cannot load")
    }
    editor.ReplaceLine(v, 1, "ONE")
    v.Fd.Alt++

    v.Fd.Journal = &editor.JInfo{Off: true}
    p := editor.EmergencyCopy(v)
    if p == "" {
        t.Fatal("no emergency copy")
    }
    if data, _ := os.ReadFile(p); string(data) != "ONE\ntwo\n" {
        t.Errorf("emergency copy = %q", data)
    }

    // (a journal written: its file open)
    jf, err := os.CreateTemp(dir, "journal")
    if err != nil {
        t.Fatal(err)
    }
    defer jf.Close()
    v.Fd.Journal = &editor.JInfo{File: jf}
    if p := editor.EmergencyCopy(v); p != "" {
        t.Errorf("copied although the journal has the changes: %s", p)
    }
}
