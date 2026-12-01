package main

import (
    "fmt"
    "os"
    "strings"
    "testing"
)

// A macro named with characters other than ASCII, run from a Latin-1
// file: found, and given its name and arguments in UTF-8.
func TestMacroNameUTF8(t *testing.T) {
    ut(t)
    d := t.TempDir()
    t.Setenv("IEDIT_PATH", d)
    writeFile(t, d+"/café.iedit", "#!/bin/sh\necho \"MSG [$IEDIT_NAME] [$IEDIT_ARGS]\"\nread rc\n")
    os.Chmod(d+"/café.iedit", 0o755)
    v := aview(t, []string{"x"})
    v.codec = newCodec("LATIN1")
    v.msgs = nil
    _, ok := command(v, fromUTF8Or(v, "café crème"), false, "")
    check(t, "found and run", ok, true)
    check(t, "its name and arguments in UTF-8", toUTF8(v, strings.Join(v.msgs, "|")), "[café] [crème]")
}

// A file that cannot be read, named with characters other than ASCII:
// the message names it as it is (not its UTF-8 bytes taken as the
// file's characters).
func TestLoadMessageName(t *testing.T) {
    ut(t)
    d := t.TempDir()
    f := d + "/zé.txt"
    writeFile(t, f, "x\n")
    os.Chmod(f, 0)
    t.Cleanup(func() { os.Chmod(f, 0o644) })
    if _, err := os.ReadFile(f); err == nil {
        t.Skip("the file can be read all the same (root)")
    }
    v := loadFile(f, false)
    check(t, "the name in the message", strings.Contains(toUTF8(v, strings.Join(v.msgs, "|")), "'"+f+"'"), true)
}

// What a file is watched as: through its directory's links, and what it
// links to; files gone from the ring are forgotten.
func TestFsFilePaths(t *testing.T) {
    ut(t)
    d := canonical(t.TempDir())
    writeFile(t, d+"/real.txt", "x\n")
    os.Symlink(d+"/real.txt", d+"/link.txt")
    watcher.pathCache = map[string]fsPaths{} // (not what a test before left)
    p := fsFilePaths(d + "/link.txt")
    check(t, "the link and its target", fmt.Sprint(p), fmt.Sprint([]string{d + "/link.txt", d + "/real.txt"}))
    check(t, "kept", len(watcher.pathCache), 1)
    ring = nil
    watcher.on = true
    t.Cleanup(func() { watcher.on = false })
    fsSync()
    check(t, "forgotten once not in the ring", len(watcher.pathCache), 0)
}
