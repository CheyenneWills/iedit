package commands_test

import (
    "fmt"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/testkit"
)

// The commands that add or move lines refuse a read-only file before
// they start: no run-time error (MERGE past the end indexed a line it
// could not add), the current line where it was, the block still marked,
// and RECOVER's lines still kept.
func TestReadonlyRefusedUpFront(t *testing.T) {
    for _, c := range []struct{ setup, cmd string }{
        {"", "merge 2 :4"}, {"", "merge 3 :4"}, {"recover", "recover"}, {"", "duplicat 2"},
        {"", "copy 1 2"}, {"", "move 1 2"}, {"", "split"}, {"", "get /nonexistent"},
        {"box", "overlaybox"}, {"box", "copy block"}, {"box", "delete block"}, {"line", "copy block"},
        {"clipline", "clipboard paste"}, {"clipbox", "clipboard paste"}, {"stream", "copy block"},
    } {
        testkit.Ut(t)
        commands.Blk = nil
        v := testkit.Aview(t, []string{"line one", "line two", "line three", "line four"})
        switch c.setup {
        case "recover":
            editor.Command(v, "delete 1", false, "")
        case "box", "clipbox":
            v.Cur = 1
            commands.CmdMark(v, "box 1 3")
        case "line", "clipline":
            v.Cur = 1
            commands.CmdMark(v, "line 2")
        case "stream":
            v.Cur, v.Colptr = 1, 3
            commands.CmdMark(v, "stream 5")
        }
        if c.setup == "clipline" || c.setup == "clipbox" {
            editor.Command(v, "clipboard copy", false, "")
        }
        if c.setup != "" && c.setup != "recover" {
            v.Cur = 3
        }
        v.Fd.Readonly = true
        cur, marked, kept := v.Cur, commands.Blk != nil, len(editor.RecoverBuf)
        v.Msgs = nil
        got := ""
        func() {
            defer func() {
                if e := recover(); e != nil {
                    got = fmt.Sprint("run-time error: ", e)
                }
            }()
            _, ok := editor.Command(v, c.cmd, false, "")
            got = fmt.Sprint(ok, " ", v.Cur == cur, " ", (commands.Blk != nil) == marked, " ", len(editor.RecoverBuf) == kept, " ", testkit.LastMsg(v, ok))
        }()
        testkit.Check(t, c.setup+" "+c.cmd, got, "false true true true "+editor.RoMessage)
    }
}

// SSAVE refused (a file in memory, no name given) does not leave the
// next SAVE without its checks.
func TestSsaveRefusedKeepsChecks(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    v.Fd.Memory = true
    commands.CmdSave(v, "", true)
    testkit.Check(t, "SSAVE with no name: refused, not forced", v.Fd.Forcesave, false)
}
