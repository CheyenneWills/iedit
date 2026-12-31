// IEDIT, a full-screen editor driven by commands and prefix commands.
//
//	usage: iedit [options] [+line[:col]] [--] [file[:line[:col]] ...]
//	       iedit [options] -pick [directory] [pattern ...]
//	       iedit --remote [--wait] [+line[:col]] file[:line[:col]] ...  (remote.go)
//	       iedit -version | -help
//
// (each option also with two dashes: --pick; iedit -help lists them, and
// HELP STARTING in the editor says more)
//
// With no file named, the file is chosen from a pick list of those below
// the current directory, which also offers a new file with no name.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package screen

import (
    "iedit/internal/editor"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// ScreenAttention lays out every logical screen, shows the messages that
// do not fit the message lines, and reads one attention.
func ScreenAttention() *editor.Aid {
    for {
        LspService()
        editor.DiskCheck()
        LspLineMsgs(editor.Screens[CurScr-1].View)
        syntax.LineMsgs(editor.Screens[CurScr-1].View)
        ScreensShow()
        if showOverflow(editor.Screens[CurScr-1].View) {
            continue
        }
        a := Read()
        if a.Key == "RESIZE" {
            ScreensGeometry()
        }
        if a.Fld != nil && a.Fld.Scr != 0 {
            CurScr = a.Fld.Scr
        } else if s := screenAt(a.Row, a.Col); s != 0 {
            CurScr = s
        }
        return a
    }
}

// ScreensShow lays out every logical screen and puts the fields on the
// terminal's screen (painted by the next scrPaint or scrRead).
func ScreensShow() {
    var fl []*editor.Field
    geo := make([]*editor.ScrGeo, len(editor.Screens))
    var order []int
    for i := 1; i <= len(editor.Screens); i++ {
        if i != CurScr {
            order = append(order, i)
        }
    }
    order = append(order, CurScr)
    crsR, crsC := 1, 1
    for _, i := range order {
        s := editor.Screens[i-1]
        editor.EnsureCurrent(s.View)
        lay, r, c := Layout(s.View, s.Top, s.Left, s.Rows, s.Cols, s.Status)
        for _, f := range lay {
            f.Scr = i
            if f.Cs == nil {
                f.Cs = s.View.Codec
            }
            fl = append(fl, f)
        }
        if i == CurScr {
            crsR, crsC = r, c
        }
        geo[i-1] = &editor.ScrGeo{Top: s.Top, Left: s.Left, Rows: s.Rows, Cols: s.Cols, FaTop: editor.Scr.FaTop, FaBot: editor.Scr.FaBot, Currow: editor.Scr.Currow,
            Cmdrow: editor.Scr.Cmdrow, Canleft: editor.Scr.Canleft, Textwrap: editor.Scr.Textwrap, Tabcols: editor.Scr.Tabcols, Autoindent: editor.Scr.Autoindent}
    }
    // (the divider between screens: the current screen's color)
    if v := CurView(); Kind == "V" && editor.ColorsOf(v)["DIVIDER"] != nil {
        for _, s := range editor.Screens[1:] {
            for i := 1; i <= s.Rows; i++ {
                fl = append(fl, editor.NewField(editor.Fid(editor.FkDivider), i, s.Left-1, 1, true, editor.AreaAttr(v, "DIVIDER", true), " "))
            }
        }
    }
    editor.Scr.Curscr = CurScr
    editor.Scr.Geo = geo
    titleUpdate(CurView()) // (the terminal's title: the current file)
    Set(fl, crsR, crsC)
    curposShow()
}

var (
    CurScr int // 1-based
)
var (
    Kind string // H, V, or D (DEFINE)
)
var (
    Sizes []int
)
var (
    Defs [][4]int // SCREEN DEFINE: each screen's lines, columns, row, column
)
var (
    ScreenMove int
)
var (
    RingSwitch *editor.View
)
var (
    RingSwitchPos []int
)

func ScreensInit(v *editor.View) {
    editor.Screens = []*editor.LScreen{{View: v}}
    CurScr = 1
    Kind = "H"
    Sizes = nil
    ScreensGeometry()
}

// ScreensGeometry works out where each screen goes.
func ScreensGeometry() {
    n := len(editor.Screens)
    // (DEFINE: where each was put -- or, the terminal now too small for
    // that, one above the other)
    if Kind == "D" {
        if len(Defs) == n && ScreenDefsFit(Defs) == "" {
            for i, d := range Defs {
                s := editor.Screens[i]
                s.Rows, s.Cols, s.Top, s.Left = d[0], d[1], d[2], d[3]
                s.Status = "draw"
            }
            return
        }
    }
    // (one above the other for now: the definition is kept, for the
    // terminal made large enough again)
    kind, given := Kind, Sizes
    if kind == "D" {
        kind, given = "H", nil
    }
    total := editor.Scr.Rows
    if kind != "H" {
        total = editor.Scr.Cols - (n - 1)
    }
    sizes := append([]int(nil), given...)
    if len(sizes) == 0 {
        each := utils.Imax(1, total/n)
        for i := 0; i < n; i++ {
            sizes = append(sizes, each)
        }
    }
    for len(sizes) < n {
        sizes = append(sizes, 0)
    }
    rest := total
    for i := 0; i < n-1; i++ {
        rest -= sizes[i]
    }
    if rest < 1 {
        // (the terminal is now too small for the sizes given: shared out
        // evenly, a row or column each at least)
        for i := range sizes {
            sizes[i] = utils.Imax(1, total/n)
        }
        rest = utils.Imax(1, total-(n-1)*sizes[0])
    }
    sizes[n-1] = rest
    pos := 1
    for i := 0; i < n; i++ {
        s := editor.Screens[i]
        if kind == "H" {
            s.Top, s.Left, s.Rows, s.Cols = pos, 1, sizes[i], editor.Scr.Cols
            pos += sizes[i]
        } else {
            s.Top, s.Left, s.Rows, s.Cols = 1, pos, editor.Scr.Rows, sizes[i]
            pos += sizes[i] + 1
        }
        // (CMDLINE ON is the last two rows of each screen, as XEDIT has
        // it: the command line and the status area -- but side by side
        // only the last screen has a status area)
        if i == n-1 || kind == "H" {
            s.Status = "draw"
        } else {
            s.Status = "space"
        }
    }
}

// MakeSibling is a new view of the same file as v, for another screen.
func MakeSibling(v *editor.View) *editor.View {
    nv := *v
    nv.Msgs = nil
    nv.Cursor = nil
    nv.Step = nil
    nv.Sch = nil
    nv.Aidpos = nil
    nv.Aidscr = nil
    nv.Aidfld = nil
    nv.PrefixIn = nil
    nv.Shown = nil // (its own, from its first layout)
    nv.Tabs = append([]int(nil), v.Tabs...)
    // (reserved, points, marks and pending stay shared: the file's)
    if v.Colors != nil {
        nv.Colors = editor.CopyColors(v.Colors)
    }
    nv.Misc = map[string]string{}
    for k, x := range v.Misc {
        nv.Misc[k] = x
    }
    nv.Preserved = nil
    if v.Ctl != nil {
        nv.Ctl = map[byte]*editor.CtlChar{}
        for k, d := range v.Ctl {
            nv.Ctl[k] = d
        }
    }
    v.Fd.Views = append(v.Fd.Views, &nv)
    return &nv
}

// DropView forgets view v.
func DropView(v *editor.View) {
    for i, w := range v.Fd.Views {
        if w == v {
            v.Fd.Views = append(v.Fd.Views[:i:i], v.Fd.Views[i+1:]...)
            return
        }
    }
}

// InRing: is view v one of the ring's?
func InRing(v *editor.View) bool {
    for _, w := range editor.Ring {
        if w == v {
            return true
        }
    }
    return false
}

// ShownElsewhere: is a view of v's file shown in a screen other than i?
func ShownElsewhere(v *editor.View, i int) bool {
    for j := 1; j <= len(editor.Screens); j++ {
        if j != i && editor.Screens[j-1].View.Fd == v.Fd {
            return true
        }
    }
    return false
}

// ViewShownElsewhere: is view v itself (not only its file) shown in a
// screen other than i?  (A view no screen shows, and not the ring's, is
// dropped.)
func ViewShownElsewhere(v *editor.View, i int) bool {
    for j := 1; j <= len(editor.Screens); j++ {
        if j != i && editor.Screens[j-1].View == v {
            return true
        }
    }
    return false
}

// handoffRing moves the ring slot of view u to another live screen
// displaying u's file when screen i stops showing u.
func handoffRing(i int, u *editor.View) {
    if !InRing(u) {
        return
    }
    for j, s := range editor.Screens {
        if j+1 != i && s.View == u {
            return
        }
    }
    for j, s := range editor.Screens {
        if j+1 != i && s.View.Fd == u.Fd {
            editor.Ring[editor.RingIndex(u)] = s.View
            return
        }
    }
}

// ShowInScreen shows view nv (a ring view) in screen i.
func ShowInScreen(i int, nv *editor.View) {
    old := editor.Screens[i-1].View
    if old == nv {
        return
    }
    if ShownElsewhere(nv, i) {
        nv = MakeSibling(nv)
    }
    handoffRing(i, old)
    editor.Screens[i-1].View = nv
    if !InRing(old) && !ViewShownElsewhere(old, i) {
        DropView(old)
    }
}

// closeScreen closes screen i.
func closeScreen(i int) {
    old := editor.Screens[i-1].View
    handoffRing(i, old) // (the ring's view of the file: one still shown)
    editor.Screens = append(editor.Screens[:i-1:i-1], editor.Screens[i:]...)
    if !InRing(old) && !ViewShownElsewhere(old, 0) {
        DropView(old)
    }
    Sizes = nil
    // (the current screen stays current, unless it is the one closed)
    if CurScr > i {
        CurScr--
    } else if CurScr == i {
        CurScr = utils.Imax(1, i-1)
    }
    CurScr = utils.Imin(utils.Imax(1, CurScr), len(editor.Screens))
    ScreensGeometry()
}

// CurView is the current logical screen's view, or nil (no screen yet).
func CurView() *editor.View {
    if CurScr < 1 || CurScr > len(editor.Screens) {
        return nil
    }
    return editor.Screens[CurScr-1].View
}

// viewAtCursor is the view of the logical screen the cursor is in (the
// current one if it is in none), or nil.
func viewAtCursor() *editor.View {
    i := screenAt(editor.Scr.Crow, editor.Scr.Ccol)
    if i == 0 {
        i = CurScr
    }
    if i < 1 || i > len(editor.Screens) {
        return nil
    }
    return editor.Screens[i-1].View
}

// screenAt is the screen holding position row, col, or 0.
func screenAt(row, col int) int {
    for i, s := range editor.Screens {
        if s.Top <= row && row < s.Top+s.Rows && s.Left <= col && col < s.Left+s.Cols {
            return i + 1
        }
    }
    return 0
}

// ScreenDefsFit is why SCREEN DEFINE's screens defs cannot be (each lines
// by columns, at row, column): "" if they can -- each 5 by 20 at least,
// within the terminal, none over another.
func ScreenDefsFit(defs [][4]int) string {
    rows, cols := editor.Scr.Rows, editor.Scr.Cols
    if rows == 0 {
        rows = 24
    }
    if cols == 0 {
        cols = 80
    }
    for i, d := range defs {
        if d[0] < 5 || d[1] < 20 {
            return "Each logical screen must have at least 5 lines and 20 columns"
        }
        if d[2]+d[0]-1 > rows || d[3]+d[1]-1 > cols {
            return "Logical screens exceed the terminal's size (" + utils.Itoa(rows) + " by " + utils.Itoa(cols) + ")"
        }
        for _, e := range defs[:i] {
            if d[2] < e[2]+e[0] && e[2] < d[2]+d[0] && d[3] < e[3]+e[1] && e[3] < d[3]+d[1] {
                return "Logical screens overlap"
            }
        }
    }
    return ""
}

// ScreensMake makes n screens of the kind given (H, V, D) with sizes or
// defs, from view v's screen.
func ScreensMake(v *editor.View, n int, kind string, sizes []int, defs [][4]int) (string, bool) {
    // (fewer screens: the one the command came from is kept -- SCREEN 1
    // leaves its file the only one shown -- in the place of the last one
    // kept if it is past it)
    if n < len(editor.Screens) && CurScr > n {
        cur := editor.Screens[CurScr-1]
        rest := append(editor.Screens[:CurScr-1:CurScr-1], editor.Screens[CurScr:]...)
        editor.Screens = append(append(rest[:n-1:n-1], cur), rest[n-1:]...)
        CurScr = n
    }
    for len(editor.Screens) > n {
        closeScreen(len(editor.Screens))
    }
    // (more: each new one shows the next file in the ring after this
    // one, round to the first; with one file, this one again)
    k, off := editor.RingIndex(v), 0
    for len(editor.Screens) < n {
        off++
        var w *editor.View
        if k >= 0 && len(editor.Ring) > 1 {
            if f := editor.Ring[(k+off)%len(editor.Ring)]; f.Fd != v.Fd {
                w = f
                if ShownElsewhere(f, 0) {
                    w = MakeSibling(f)
                }
            }
        }
        if w == nil {
            w = MakeSibling(v)
        }
        editor.Screens = append(editor.Screens, &editor.LScreen{View: w})
    }
    Kind = kind
    Sizes = sizes
    Defs = defs
    CurScr = utils.Imin(CurScr, len(editor.Screens))
    ScreensGeometry()
    return editor.Succeed()
}
