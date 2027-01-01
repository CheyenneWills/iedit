package screen_test

import (
    "testing"

    "iedit/internal/screen"
    "iedit/internal/testkit"
)

// Key contexts: SET KEY [context] name ..., the settings kept apart from
// the key's for everywhere; QUERY and EXTRACT of them; taking one away;
// SET KEY ENTER (for everywhere) taking away ENTER's RETURN in the text,
// as on XEDIT; SET PFn leaving a context's setting of the key alone.
func TestKeyContexts(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b"})
    km := screen.KeymapOf(v)
    testkit.Check(t, "the default: ENTER in the text", km.Fn["FILEAREA:ENTER"], "RETURN")
    testkit.Bc(v, "set key cmdl a-up command ?")
    testkit.Bc(v, "set key filea a-up cursorup")
    testkit.Check(t, "CMDLINE's", km.Cmd["CMDLINE:A-UP"], "?")
    testkit.Check(t, "FILEAREA's", km.Fn["FILEAREA:A-UP"], "CURSORUP")
    _, everywhere := km.Cmd["A-UP"]
    testkit.Check(t, "nothing for everywhere", everywhere, false)
    testkit.Check(t, "QUERY KEY CMDLINE A-UP", qKeyText(v, "CMDLINE A-UP"), "CMDLINE A-UP COMMAND ?")
    testkit.Check(t, "QUERY KEY PREFIX A-UP: everywhere's", qKeyText(v, "PREFIX A-UP"), "PREFIX A-UP (none)")
    testkit.Check(t, "QUERY KEY A-UP: everywhere's (EXTRACT)", qKeyText(v, "A-UP"), "A-UP (none)")
    testkit.Check(t, "QUERY KEY A-UP shows the contexts", testkit.Q(v, "key a-up"),
        "KEY A-UP (none) | KEY A-UP FILEAREA: CURSORUP | KEY A-UP CMDLINE: COMMAND ?")
    testkit.Bc(v, "set key a-up command top")
    testkit.Check(t, "everywhere given: the contexts' own stay", qKeyText(v, "CMDLINE A-UP")+" | "+qKeyText(v, "A-UP"),
        "CMDLINE A-UP COMMAND ? | A-UP COMMAND top")
    testkit.Bc(v, "set key cmdline a-up")
    _, there := km.Cmd["CMDLINE:A-UP"]
    testkit.Check(t, "SET KEY CMDLINE A-UP alone takes it away", there, false)
    testkit.Check(t, "... and leaves everywhere's", km.Cmd["A-UP"], "top")
    testkit.Bc(v, "set keydef res mouse1 ; top; next")
    testkit.Check(t, "KEYDEF with a context", km.Cmd["RESERVED:MOUSE1"]+" "+km.Sep["RESERVED:MOUSE1"], "top; next ;")
    testkit.Bc(v, "set key enter")
    _, ret := km.Fn["FILEAREA:ENTER"]
    testkit.Check(t, "SET KEY ENTER: Enter is ENTER in the text too", ret, false)
    testkit.Bc(v, "set key filearea f5 command bottom")
    testkit.Bc(v, "set pf5 top")
    testkit.Check(t, "SET PF5 leaves FILEAREA's F5", km.Cmd["FILEAREA:F5"], "bottom")
    testkit.Check(t, "not a context or key", testkit.Bc(v, "set key nowhere a-up command top"), "ERROR Invalid operand: nowhere a-up command top")
    testkit.Check(t, "keyBare", screen.KeyBare("CMDLINE:A-UP")+" "+screen.KeyBare("A-:")+" "+screen.KeyCtxOf("GUTTER:MOUSE1"), "A-UP A-: GUTTER")
}
