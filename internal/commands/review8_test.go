package commands_test

import (
    "fmt"
    "os"
    "strings"
    "testing"

    "iedit/internal/editor"
    "iedit/internal/testkit"
)

// A macro named with characters other than ASCII, run from a Latin-1
// file: found, and given its name and arguments in UTF-8.
func TestMacroNameUTF8(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Setenv("IEDIT_PATH", d)
    testkit.WriteFile(t, d+"/café.iedit", "#!/bin/sh\necho \"MSG [$IEDIT_NAME] [$IEDIT_ARGS]\"\nread rc\n")
    os.Chmod(d+"/café.iedit", 0o755)
    v := testkit.Aview(t, []string{"x"})
    v.Codec = editor.NewCodec("LATIN1")
    v.Msgs = nil
    _, ok := editor.Command(v, editor.FromUTF8Or(v, "café crème"), false, "")
    testkit.Check(t, "found and run", ok, true)
    testkit.Check(t, "its name and arguments in UTF-8", editor.ToUTF8(v, strings.Join(v.Msgs, "|")), "[café] [crème]")
}

// A file that cannot be read, named with characters other than ASCII:
// the message names it as it is (not its UTF-8 bytes taken as the
// file's characters).
func TestLoadMessageName(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    f := d + "/zé.txt"
    testkit.WriteFile(t, f, "x\n")
    os.Chmod(f, 0)
    t.Cleanup(func() { os.Chmod(f, 0o644) })
    if _, err := os.ReadFile(f); err == nil {
        t.Skip("the file can be read all the same (root)")
    }
    v := editor.LoadFile(f, false)
    testkit.Check(t, "the name in the message", strings.Contains(editor.ToUTF8(v, strings.Join(v.Msgs, "|")), "'"+f+"'"), true)
}

// What a file is watched as: through its directory's links, and what it
// links to; files gone from the ring are forgotten.
func TestFsFilePaths(t *testing.T) {
    testkit.Ut(t)
    d := editor.Canonical(t.TempDir())
    testkit.WriteFile(t, d+"/real.txt", "x\n")
    os.Symlink(d+"/real.txt", d+"/link.txt")
    editor.Watcher.PathCache = map[string]editor.FsPaths{} // (not what a test before left)
    p := editor.FsFilePaths(d + "/link.txt")
    testkit.Check(t, "the link and its target", fmt.Sprint(p), fmt.Sprint([]string{d + "/link.txt", d + "/real.txt"}))
    testkit.Check(t, "kept", len(editor.Watcher.PathCache), 1)
    editor.Ring = nil
    editor.Watcher.On = true
    t.Cleanup(func() { editor.Watcher.On = false })
    editor.FsSync()
    testkit.Check(t, "forgotten once not in the ring", len(editor.Watcher.PathCache), 0)
}
