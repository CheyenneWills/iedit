// Key contexts: what a key does in one part of the screen.
//
// SET KEY [context] name ..., SET KEYDEF [context] name ...: a key may be
// given a function or commands for one context -- where the cursor is
// (for a mouse button, where the pointer is) -- over what it does
// everywhere else:
//
//	FILEAREA  the file's text, Top and End of File, hex columns, input
//	          mode's lines and power typing's
//	PREFIX    the prefix area
//	CMDLINE   the command line
//	RESERVED  reserved lines (SET RESERVED)
//	SHADOW    shadow lines (lines not displayed), their prefix area too
//	GUTTER    git's markers and the folding marks beside the text
//	IDLINE    the ID line
//	STATUS    the status area
//
// A key's setting for its context comes first, then its setting for
// everywhere (SET KEY without a context, SET PFn), then what it does of
// its own.  The settings are kept in the file's key map under the names
// CONTEXT:KEY (CMDLINE:A-UP), beside those for everywhere.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "sort"
    "strings"
)

// keyContexts is the contexts, in order, with their minimum abbreviations.
var keyContexts = []struct {
    name string
    min  int
}{
    {"FILEAREA", 5}, {"PREFIX", 3}, {"CMDLINE", 4}, {"RESERVED", 3},
    {"SHADOW", 4}, {"GUTTER", 3}, {"IDLINE", 2}, {"STATUS", 4},
}

// keyContextWord is the context word w names (FILEA is FILEAREA).
func keyContextWord(w string) (string, bool) {
    u := upper(w)
    for _, c := range keyContexts {
        if abbrev(u, c.name, c.min) {
            return c.name, true
        }
    }
    return "", false
}

// keyContextSplit: a SET KEY operand string s starting with a context
// word followed by more -- the context and the rest; else "" and s.
func keyContextSplit(s string) (string, string) {
    sc := scan(s)
    sc.Blanks()
    w := sc.UptoOrEnd(csBlank)
    if ctx, ok := keyContextWord(w); ok {
        sc.Blanks()
        if !sc.AtEnd() {
            return ctx, sc.TabEnd()
        }
    }
    return "", s
}

// fieldContext is the context field f is in ("" for none).
func fieldContext(f *Field) string {
    if f == nil {
        return ""
    }
    switch f.id.kind {
    case fkData, fkHex, fkInput, fkInputzone, fkPower, fkPowerline:
        return "FILEAREA"
    case fkPrefix:
        if f.id.sub == "SHADOW" {
            return "SHADOW"
        }
        return "PREFIX"
    case fkCmd, fkArrow:
        return "CMDLINE"
    case fkReserved:
        return "RESERVED"
    case fkShadow:
        return "SHADOW"
    case fkGitmark, fkFoldmark, fkDiagmark, fkGutter:
        return "GUTTER"
    case fkID:
        return "IDLINE"
    case fkStat, fkCurpos, fkMacro:
        return "STATUS"
    }
    return ""
}

// scrContextAt is the context at screen row r, column c.
func scrContextAt(r, c int) string {
    f, _, ok := scrFieldAt(r, c)
    if !ok {
        return ""
    }
    return fieldContext(f)
}

// scrKeyPos: where the mouse pointer was for the mouse key being read
// (its context is there, not the cursor's); nil for a key.
var scrKeyPos *[2]int

// scrKeyContext is the context of the key being read.
func scrKeyContext() string {
    if scrKeyPos != nil {
        return scrContextAt(scrKeyPos[0], scrKeyPos[1])
    }
    return scrContextAt(scr.crow, scr.ccol)
}

// keyBare is key name k without its context (CMDLINE:A-UP is A-UP).
func keyBare(k string) string {
    if ctx, rest, ok := strings.Cut(k, ":"); ok {
        for _, c := range keyContexts {
            if c.name == ctx {
                return rest
            }
        }
    }
    return k
}

// keyCtxOf is the context of key name k ("" for everywhere).
func keyCtxOf(k string) string {
    if b := keyBare(k); b != k {
        return k[:len(k)-len(b)-1]
    }
    return ""
}

// keyResolve is the name key k goes by where it is pressed: CONTEXT:K if
// that is given something (or starts a chord), else k.
func keyResolve(k string) string {
    if k == "ESC" || k == "RESIZE" || k == "LSP" || k == "PASTE" || k == "MOUSE" {
        return k
    }
    ctx := scrKeyContext()
    if ctx == "" {
        return k
    }
    q := ctx + ":" + k
    _, f := scr.keyfunc[q]
    _, c := scr.keycmd[q]
    _, a := scr.aidkeys[q]
    if f || c || a || keyChordStarts(scrKeys(), q) {
        return q
    }
    return k
}

// keyContextsGiven is the contexts key k (bare) is given something in,
// in view v's file, in order.
func keyContextsGiven(v *View, k string) []string {
    km := keymapOf(v)
    var l []string
    for _, c := range keyContexts {
        q := c.name + ":" + k
        _, f := km.fn[q]
        _, x := km.cmd[q]
        if f || x {
            l = append(l, c.name)
        }
    }
    return l
}

// keyBindingsSorted is the keys of binding table t, each key's setting
// for everywhere first, then its contexts' in order.
func keyBindingsSorted(t map[string]string) []string {
    ks := make([]string, 0, len(t))
    for k := range t {
        ks = append(ks, k)
    }
    rank := func(k string) int {
        ctx := keyCtxOf(k)
        if ctx == "" {
            return 0
        }
        for i, c := range keyContexts {
            if c.name == ctx {
                return i + 1
            }
        }
        return len(keyContexts) + 1
    }
    sort.Slice(ks, func(i, j int) bool {
        bi, bj := keyBare(ks[i]), keyBare(ks[j])
        if bi != bj {
            return bi < bj
        }
        return rank(ks[i]) < rank(ks[j])
    })
    return ks
}
