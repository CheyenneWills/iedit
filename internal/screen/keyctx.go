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

package screen

import (
    "sort"
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// KeyContexts is the contexts, in order, with their minimum abbreviations.
var KeyContexts = []struct {
    Name string
    min  int
}{
    {"FILEAREA", 5}, {"PREFIX", 3}, {"CMDLINE", 4}, {"RESERVED", 3},
    {"SHADOW", 4}, {"GUTTER", 3}, {"IDLINE", 2}, {"STATUS", 4},
}

// keyContextWord is the context word w names (FILEA is FILEAREA).
func keyContextWord(w string) (string, bool) {
    u := utils.Upper(w)
    for _, c := range KeyContexts {
        if utils.Abbrev(u, c.Name, c.min) {
            return c.Name, true
        }
    }
    return "", false
}

// KeyContextSplit: a SET KEY operand string s starting with a context
// word followed by more -- the context and the rest; else "" and s.
func KeyContextSplit(s string) (string, string) {
    sc := utils.Scan(s)
    sc.Blanks()
    w := sc.UptoOrEnd(utils.CsBlank)
    if ctx, ok := keyContextWord(w); ok {
        sc.Blanks()
        if !sc.AtEnd() {
            return ctx, sc.TabEnd()
        }
    }
    return "", s
}

// fieldContext is the context field f is in ("" for none).
func fieldContext(f *editor.Field) string {
    if f == nil {
        return ""
    }
    switch f.Id.Kind {
    case editor.FkData, editor.FkHex, editor.FkInput, editor.FkInputzone, editor.FkPower, editor.FkPowerline:
        return "FILEAREA"
    case editor.FkPrefix:
        if f.Id.Sub == "SHADOW" {
            return "SHADOW"
        }
        return "PREFIX"
    case editor.FkCmd, editor.FkArrow:
        return "CMDLINE"
    case editor.FkReserved:
        return "RESERVED"
    case editor.FkShadow:
        return "SHADOW"
    case editor.FkGitmark, editor.FkFoldmark, editor.FkDiagmark, editor.FkGutter:
        return "GUTTER"
    case editor.FkID:
        return "IDLINE"
    case editor.FkStat, editor.FkCurpos, editor.FkMacro:
        return "STATUS"
    }
    return ""
}

// scrContextAt is the context at screen row r, column c.
func scrContextAt(r, c int) string {
    f, _, ok := FieldAt(r, c)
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
    return scrContextAt(editor.Scr.Crow, editor.Scr.Ccol)
}

// KeyBare is key name k without its context (CMDLINE:A-UP is A-UP).
func KeyBare(k string) string {
    if ctx, rest, ok := strings.Cut(k, ":"); ok {
        for _, c := range KeyContexts {
            if c.Name == ctx {
                return rest
            }
        }
    }
    return k
}

// KeyCtxOf is the context of key name k ("" for everywhere).
func KeyCtxOf(k string) string {
    if b := KeyBare(k); b != k {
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
    _, f := editor.Scr.Keyfunc[q]
    _, c := editor.Scr.Keycmd[q]
    _, a := editor.Scr.Aidkeys[q]
    if f || c || a || KeyChordStarts(scrKeys(), q) {
        return q
    }
    return k
}

// KeyContextsGiven is the contexts key k (bare) is given something in,
// in view v's file, in order.
func KeyContextsGiven(v *editor.View, k string) []string {
    km := KeymapOf(v)
    var l []string
    for _, c := range KeyContexts {
        q := c.Name + ":" + k
        _, f := km.Fn[q]
        _, x := km.Cmd[q]
        if f || x {
            l = append(l, c.Name)
        }
    }
    return l
}

// KeyBindingsSorted is the keys of binding table t, each key's setting
// for everywhere first, then its contexts' in order.
func KeyBindingsSorted(t map[string]string) []string {
    ks := make([]string, 0, len(t))
    for k := range t {
        ks = append(ks, k)
    }
    rank := func(k string) int {
        ctx := KeyCtxOf(k)
        if ctx == "" {
            return 0
        }
        for i, c := range KeyContexts {
            if c.Name == ctx {
                return i + 1
            }
        }
        return len(KeyContexts) + 1
    }
    sort.Slice(ks, func(i, j int) bool {
        bi, bj := KeyBare(ks[i]), KeyBare(ks[j])
        if bi != bj {
            return bi < bj
        }
        return rank(ks[i]) < rank(ks[j])
    })
    return ks
}
