package main

import (
    "os"
    "path/filepath"
    "testing"
)

// SET CURDIR: the directory changes, the files being edited keep theirs
// (their names relative to the new directory when below it, else in
// full), - goes back, ~ is home, and a directory that is not there is
// refused.
func TestSetCurdir(t *testing.T) {
    ut(t)
    top := t.TempDir()
    t.Chdir(top)
    os.MkdirAll("a/sub", 0o755)
    os.MkdirAll("b", 0o755)
    os.WriteFile("a/f.txt", []byte("one\n"), 0o644)
    v := loadFile("a/f.txt", false)
    ring = []*View{v}
    wd := func() string { d, _ := os.Getwd(); return d }

    check(t, "SET CURDIR a", bc(v, "set curdir a"), "one")
    check(t, "now in a", wd(), filepath.Join(top, "a"))
    check(t, "the file's name from there", v.fname, "f.txt")
    check(t, "QUERY CURDIR", q(v, "curdir"), "CURDIR "+filepath.Join(top, "a"))
    // (not below the new directory: in full)
    check(t, "not below it", bc(v, "set curd sub")+" "+v.fname, "one "+filepath.Join(top, "a/f.txt"))
    check(t, "SET CURDIR -", bc(v, "set curdir -")+" "+v.fname, "one f.txt")
    check(t, "SET CURDIR ..", bc(v, "set curdir ..")+" "+v.fname, "one a/f.txt")
    bc(v, "set curdir b")
    check(t, "SAVE writes the file where it was", bc(v, "change /one/two/ *")+" "+bc(v, "save"), "two two")
    data, _ := os.ReadFile(filepath.Join(top, "a/f.txt"))
    check(t, "saved", string(data), "two\n")
    t.Setenv("HOME", filepath.Join(top, "b"))
    bc(v, "set curdir ~")
    check(t, "SET CURDIR ~", wd(), filepath.Join(top, "b"))
    check(t, "not there", bc(v, "set curdir nosuch"), "ERROR Directory not changed: nosuch does not exist")
    os.WriteFile("g.txt", nil, 0o644)
    check(t, "not a directory", bc(v, "set curdir g.txt"), "ERROR Directory not changed: g.txt is not a directory")
    check(t, "no operand", bc(v, "set curdir"), "ERROR "+"Missing operand(s)")
}
