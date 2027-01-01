package commands_test

import (
    "os"
    "path/filepath"
    "testing"

    "iedit/internal/editor"
    "iedit/internal/testkit"
)

// SET CURDIR: the directory changes, the files being edited keep theirs
// (their names relative to the new directory when below it, else in
// full), - goes back, ~ is home, and a directory that is not there is
// refused.
func TestSetCurdir(t *testing.T) {
    testkit.Ut(t)
    top := t.TempDir()
    t.Chdir(top)
    os.MkdirAll("a/sub", 0o755)
    os.MkdirAll("b", 0o755)
    os.WriteFile("a/f.txt", []byte("one\n"), 0o644)
    v := editor.LoadFile("a/f.txt", false)
    editor.Ring = []*editor.View{v}
    wd := func() string { d, _ := os.Getwd(); return d }

    testkit.Check(t, "SET CURDIR a", testkit.Bc(v, "set curdir a"), "one")
    testkit.Check(t, "now in a", wd(), filepath.Join(top, "a"))
    testkit.Check(t, "the file's name from there", v.Fname, "f.txt")
    testkit.Check(t, "QUERY CURDIR", testkit.Q(v, "curdir"), "CURDIR "+filepath.Join(top, "a"))
    // (not below the new directory: in full)
    testkit.Check(t, "not below it", testkit.Bc(v, "set curd sub")+" "+v.Fname, "one "+filepath.Join(top, "a/f.txt"))
    testkit.Check(t, "SET CURDIR -", testkit.Bc(v, "set curdir -")+" "+v.Fname, "one f.txt")
    testkit.Check(t, "SET CURDIR ..", testkit.Bc(v, "set curdir ..")+" "+v.Fname, "one a/f.txt")
    testkit.Bc(v, "set curdir b")
    testkit.Check(t, "SAVE writes the file where it was", testkit.Bc(v, "change /one/two/ *")+" "+testkit.Bc(v, "save"), "two two")
    data, _ := os.ReadFile(filepath.Join(top, "a/f.txt"))
    testkit.Check(t, "saved", string(data), "two\n")
    t.Setenv("HOME", filepath.Join(top, "b"))
    testkit.Bc(v, "set curdir ~")
    testkit.Check(t, "SET CURDIR ~", wd(), filepath.Join(top, "b"))
    testkit.Check(t, "not there", testkit.Bc(v, "set curdir nosuch"), "ERROR Directory not changed: nosuch does not exist")
    os.WriteFile("g.txt", nil, 0o644)
    testkit.Check(t, "not a directory", testkit.Bc(v, "set curdir g.txt"), "ERROR Directory not changed: g.txt is not a directory")
    testkit.Check(t, "no operand", testkit.Bc(v, "set curdir"), "ERROR "+"Missing operand(s)")
}
