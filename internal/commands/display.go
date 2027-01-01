// Settings for what the screen shows: CMATCH and FOLD, AUTOINDENT, the
// gutter, SHOWMATCH, SHOWCLASS, SET TITLE and SET SCREEN; QUERY SYNRULE.

package commands

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// CMATCH and FOLD

// CmdCmatch: CMATCH.
func CmdCmatch(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, s)
    }
    bykey := v.Bykey && v.Aidpos != nil && v.Aidpos[1] != 0
    l, c := v.Cur, v.Colptr
    if bykey {
        l, c = v.Aidpos[0], v.Aidpos[1]
    }
    c, ok := syntax.BracketAt(v, l, c)
    if !ok {
        return editor.Emsg(v, "No bracket here")
    }
    p, ok := syntax.BracketMap(v).Partner[syntax.Bkey(l, c)]
    if !ok {
        return editor.Emsg(v, "The bracket is in a comment or string")
    }
    if len(p) == 0 {
        return editor.Emsg(v, "No matching bracket")
    }
    if bykey {
        if _, shown := v.Shown[p[0]]; !shown {
            v.Cur = p[0]
        }
        editor.ShowSpan(v, p[1], 1)
        v.Cursor = editor.DataCursor(v, p[0], p[1])
    } else {
        v.Cur = p[0]
        v.Colptr = p[1]
    }
    return editor.Succeed()
}

// CmdFold: FOLD [ALL].
func CmdFold(v *editor.View, s string) (string, bool) {
    a := utils.Upper(utils.TrimBoth(s))
    if a == "ALL" {
        n := 0
        l := 1
        for l <= v.Nl() {
            if e, ok := syntax.BracketMap(v).Foldend[l]; ok {
                syntax.FoldLines(v, l+1, e-1)
                n++
                l = e
            } else {
                l++
            }
        }
        editor.Msg(v, utils.Itoa(n)+" block(s) folded")
        return editor.Succeed()
    }
    if a != "" {
        return editor.BadOperand(v, s)
    }
    l := v.Cur
    if v.Bykey && v.Aidpos != nil {
        l = v.Aidpos[0]
    }
    if !(1 <= l && l <= v.Nl()) {
        return editor.Emsg(v, "No block to fold here")
    }
    if l < v.Nl() && !editor.InDisplay(v, l+1) {
        e := v.Nl()
        if x, ok := syntax.BracketMap(v).Foldend[l]; ok {
            e = x - 1
        }
        for k := l + 1; k <= e; k++ {
            if editor.InDisplay(v, k) {
                break
            }
            v.Ln(k).Sel = v.DispLo
        }
        return editor.Succeed()
    }
    e, ok := syntax.BracketMap(v).Foldend[l]
    if !ok {
        return editor.Emsg(v, "No block to fold here")
    }
    syntax.FoldLines(v, l+1, e-1)
    return editor.Succeed()
}

// SET and QUERY

func SetAutoindent(v *editor.View, s string) (string, bool) {
    return editor.SetOnoff(v, s, &v.Autoindent, 0)
}

func QAutoindent(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("AUTOINDENT", editor.OnOff(v.Autoindent))
}

// SetGutter: GUTTER ON [LEFT|RIGHT] | OFF.
func SetGutter(v *editor.View, s string) (string, bool) {
    w := editor.WordList(utils.Upper(s))
    if len(w) > 0 {
        switch w[0] {
        case "OFF":
            if len(w) == 1 {
                v.Gutter = ""
                return editor.Succeed()
            }
        case "ON":
            if len(w) == 1 {
                v.Gutter = "PREFIX"
                return editor.Succeed()
            }
            if len(w) == 2 {
                for _, x := range []string{"LEFT", "RIGHT"} {
                    if utils.Abbrev(w[1], x, 1) {
                        v.Gutter = x
                        return editor.Succeed()
                    }
                }
            }
        }
    }
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    return editor.BadOperand(v, s)
}

func QGutter(v *editor.View, a string) (*editor.QRes, bool) {
    if v.Gutter == "" {
        return editor.Qr("GUTTER", "OFF")
    }
    return editor.Qr("GUTTER", "ON", syntax.GutterSide(v))
}

func SetShowclass(v *editor.View, s string) (string, bool) {
    return editor.SetOnoff(v, s, &syntax.ShowClass, 0)
}

func QShowclass(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("SHOWCLASS", editor.OnOff(syntax.ShowClass))
}

// SetScreen: SCReen n [Horizontal|Vertical] | SCReen Size r1 r2 ... |
// SCReen Width c1 c2 ...
func SetScreen(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    a := utils.Upper(w[0])
    kind := "H"
    var sizes []int
    var defs [][4]int
    n := 0
    if utils.Abbrev(a, "DEFINE", 1) {
        // DEFINE lines cols row col ...: each screen as given, as XEDIT's
        // (16 at most, each 5 lines by 20 columns at least)
        if len(w) < 5 || (len(w)-1)%4 != 0 {
            return editor.BadOperand(v, strings.Join(w[1:], " "))
        }
        for i := 1; i < len(w); i += 4 {
            var d [4]int
            for j := 0; j < 4; j++ {
                k, ok := editor.Number(w[i+j])
                if !ok || k <= 0 {
                    return editor.BadOperand(v, w[i+j])
                }
                d[j] = k
            }
            defs = append(defs, d)
        }
        if len(defs) > 16 {
            return editor.Emsg(v, "Too many logical screens defined (16 at most)")
        }
        if why := screen.ScreenDefsFit(defs); why != "" {
            return editor.Emsg(v, why)
        }
        return screen.ScreensMake(v, len(defs), "D", nil, defs)
    }
    if utils.Abbrev(a, "SIZE", 1) || utils.Abbrev(a, "WIDTH", 1) {
        if a[0] == 'S' {
            kind = "H"
        } else {
            kind = "V"
        }
        sizes = []int{}
        for _, x := range w[1:] {
            k, ok := editor.Number(x)
            if !ok || k <= 0 {
                return editor.BadOperand(v, x)
            }
            sizes = append(sizes, k)
        }
        n = len(sizes)
    } else {
        k, ok := editor.Number(a)
        if !ok {
            return editor.BadOperand(v, w[0])
        }
        n = k
        if len(w) > 1 {
            a = utils.Upper(w[1])
            if utils.Abbrev(a, "HORIZONTAL", 1) {
                kind = "H"
            } else if utils.Abbrev(a, "VERTICAL", 1) {
                kind = "V"
            } else {
                return editor.BadOperand(v, w[1])
            }
        }
    }
    minsize := 7
    if kind != "H" {
        minsize = 20
    }
    if !(1 <= n && n <= 8) {
        return editor.BadOperand(v, utils.Itoa(n))
    }
    room := editor.Scr.Rows
    if kind != "H" {
        room = editor.Scr.Cols
    }
    if n*minsize > room {
        return editor.Emsg(v, "The screen is too small for "+utils.Itoa(n)+" screens")
    }
    for _, x := range sizes {
        if x < minsize {
            u := " rows"
            if kind != "H" {
                u = " columns"
            }
            return editor.Emsg(v, "Each screen needs at least "+utils.Itoa(minsize)+u)
        }
    }
    // (the sizes given leave the last screen its least, with the lines
    // between side by side ones)
    if len(sizes) > 0 {
        used := 0
        for i := 0; i < n-1 && i < len(sizes); i++ {
            used += sizes[i]
        }
        if kind != "H" {
            used += n - 1
        }
        if room-used < minsize {
            return editor.Emsg(v, "The sizes add up to more than the screen")
        }
    }
    return screen.ScreensMake(v, n, kind, sizes, nil)
}

// SetShowmatch: SET SHOWMATCH target | OFF.
func SetShowmatch(v *editor.View, s string) (string, bool) {
    if t := utils.TrimBoth(s); t == "" {
        return editor.MissingOperand(v)
    } else if utils.Upper(t) == "OFF" {
        v.Showmatch = nil
        return editor.Succeed()
    }
    sc := utils.Scan(s)
    sc.Blanks()
    t, ok := editor.TgtScan(sc)
    if !ok || t.Kind != editor.TkString {
        return editor.BadOperand(v, s)
    }
    sc.Blanks()
    if !sc.AtEnd() {
        return editor.BadOperand(v, s)
    }
    v.Showmatch = t
    return editor.Succeed()
}

// QShowmatch: QUERY SHOWMATCH.
func QShowmatch(v *editor.View, a string) (*editor.QRes, bool) {
    if v.Showmatch == nil {
        return editor.Qr("SHOWMATCH", "OFF")
    }
    return editor.Qr("SHOWMATCH", editor.ToUTF8(v, v.Showmatch.Text))
}

// QSynrule: QUERY SYNRULE [line col].
func QSynrule(v *editor.View, a string) (*editor.QRes, bool) {
    l, c := v.Cur, v.Colptr
    if v.Aidpos != nil && v.Aidpos[1] > 0 {
        l, c = v.Aidpos[0], v.Aidpos[1]
    }
    if w := editor.WordList(a); len(w) == 2 {
        n1, ok1 := editor.Number(w[0])
        n2, ok2 := editor.Number(w[1])
        if !ok1 || !ok2 {
            return nil, false
        }
        l, c = n1, n2
    } else if len(w) != 0 {
        return nil, false
    }
    return editor.QrLines("SYNRULE", syntax.RuleAt(v, l, c))
}

// SetTitle: TITLE ON|OFF [format]: the file in the terminal's
// title bar; every file's, as SCREEN is.  OFF puts the terminal's own
// title back.
func SetTitle(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    w := utils.Upper(sc.UptoOrEnd(utils.CsBlank))
    on, ok := editor.Onoff(w)
    if !ok {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    sc.Blanks()
    if f := utils.Trim(sc.TabEnd()); f != "" {
        if !on {
            return editor.BadOperand(v, f)
        }
        screen.TermTitle.Format = editor.ToUTF8(v, f)
    }
    if screen.TermTitle.On && !on && editor.Scr.Stty != "" && screen.TermTitle.Shown != "" {
        // (the terminal's own title back, and saved again for ON)
        screen.TitleRestore()
        screen.TitleSave()
    }
    screen.TermTitle.On = on
    screen.TermTitle.Shown = ""
    return editor.Succeed()
}

func QTitle(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TITLE", editor.OnOff(screen.TermTitle.On), screen.TermTitle.Format)
}
