package main

import (
    "os"
    "path/filepath"
    "strings"
    "testing"
)

// A run-time error in a command is recovered, and its report written to
// the state directory.
func TestProtectWritesReport(t *testing.T) {
    t.Setenv("XDG_STATE_HOME", t.TempDir())
    _, errText := protect(func() string { panic("test failure") })
    if !strings.HasPrefix(errText, "test failure (report in ") {
        t.Fatalf("errText = %q", errText)
    }
    p := strings.TrimSuffix(strings.TrimPrefix(errText, "test failure (report in "), ")")
    data, err := os.ReadFile(p)
    if err != nil {
        t.Fatalf("no report: %v", err)
    }
    if !strings.Contains(string(data), "test failure") || !strings.Contains(string(data), "goroutine") {
        t.Errorf("report lacks the error or the stack:\n%s", data)
    }
}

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
    edInit()
    v := loadFile(name, false)
    if v == nil {
        t.Fatal("cannot load")
    }
    replaceLine(v, 1, "ONE")
    v.fd.alt++

    v.fd.journal = &JInfo{off: true}
    p := emergencyCopy(v)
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
    v.fd.journal = &JInfo{file: jf}
    if p := emergencyCopy(v); p != "" {
        t.Errorf("copied although the journal has the changes: %s", p)
    }
}
