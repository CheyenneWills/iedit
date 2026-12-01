package main

import "testing"

// Key contexts: SET KEY [context] name ..., the settings kept apart from
// the key's for everywhere; QUERY and EXTRACT of them; taking one away;
// SET KEY ENTER (for everywhere) taking away ENTER's RETURN in the text,
// as on XEDIT; SET PFn leaving a context's setting of the key alone.
func TestKeyContexts(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b"})
    km := keymapOf(v)
    check(t, "the default: ENTER in the text", km.fn["FILEAREA:ENTER"], "RETURN")
    bc(v, "set key cmdl a-up command ?")
    bc(v, "set key filea a-up cursorup")
    check(t, "CMDLINE's", km.cmd["CMDLINE:A-UP"], "?")
    check(t, "FILEAREA's", km.fn["FILEAREA:A-UP"], "CURSORUP")
    _, everywhere := km.cmd["A-UP"]
    check(t, "nothing for everywhere", everywhere, false)
    check(t, "QUERY KEY CMDLINE A-UP", qKeyText(v, "CMDLINE A-UP"), "CMDLINE A-UP COMMAND ?")
    check(t, "QUERY KEY PREFIX A-UP: everywhere's", qKeyText(v, "PREFIX A-UP"), "PREFIX A-UP (none)")
    check(t, "QUERY KEY A-UP: everywhere's (EXTRACT)", qKeyText(v, "A-UP"), "A-UP (none)")
    check(t, "QUERY KEY A-UP shows the contexts", q(v, "key a-up"),
        "KEY A-UP (none) | KEY A-UP FILEAREA: CURSORUP | KEY A-UP CMDLINE: COMMAND ?")
    bc(v, "set key a-up command top")
    check(t, "everywhere given: the contexts' own stay", qKeyText(v, "CMDLINE A-UP")+" | "+qKeyText(v, "A-UP"),
        "CMDLINE A-UP COMMAND ? | A-UP COMMAND top")
    bc(v, "set key cmdline a-up")
    _, there := km.cmd["CMDLINE:A-UP"]
    check(t, "SET KEY CMDLINE A-UP alone takes it away", there, false)
    check(t, "... and leaves everywhere's", km.cmd["A-UP"], "top")
    bc(v, "set keydef res mouse1 ; top; next")
    check(t, "KEYDEF with a context", km.cmd["RESERVED:MOUSE1"]+" "+km.sep["RESERVED:MOUSE1"], "top; next ;")
    bc(v, "set key enter")
    _, ret := km.fn["FILEAREA:ENTER"]
    check(t, "SET KEY ENTER: Enter is ENTER in the text too", ret, false)
    bc(v, "set key filearea f5 command bottom")
    bc(v, "set pf5 top")
    check(t, "SET PF5 leaves FILEAREA's F5", km.cmd["FILEAREA:F5"], "bottom")
    check(t, "not a context or key", bc(v, "set key nowhere a-up command top"), "ERROR Invalid operand: nowhere a-up command top")
    check(t, "keyBare", keyBare("CMDLINE:A-UP")+" "+keyBare("A-:")+" "+keyCtxOf("GUTTER:MOUSE1"), "A-UP A-: GUTTER")
}
