// Logical screens (SET SCREEN).
//
// The terminal can be split into several logical screens, one above the
// other (SCREEN n, SCREEN SIZE r1 r2 ...), side by side (SCREEN n
// Vertical, SCREEN WIDTH c1 c2 ...), or laid out as given (SCREEN DEFINE
// lines cols row col ...).  Each has its own ID line, message lines,
// file area and command line; the status area is on the last (on each,
// one above the other or as defined).
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import "strings"

// LScreen is a logical screen.
type LScreen struct {
    view       *View
    top, left  int
    rows, cols int
    status     string // "draw", "space" or ""
}

var (
    screens       []*LScreen
    curScr        int    // 1-based
    scrKind       string // H, V, or D (DEFINE)
    scrSizes      []int
    scrDefs       [][4]int // SCREEN DEFINE: each screen's lines, columns, row, column
    screenMove    int
    ring          []*View
    ringSwitch    *View
    ringSwitchPos []int
)

func screensInit(v *View) {
    screens = []*LScreen{{view: v}}
    curScr = 1
    scrKind = "H"
    scrSizes = nil
    screensGeometry()
}

// screensGeometry works out where each screen goes.
func screensGeometry() {
    n := len(screens)
    // (DEFINE: where each was put -- or, the terminal now too small for
    // that, one above the other)
    if scrKind == "D" {
        if len(scrDefs) == n && screenDefsFit(scrDefs) == "" {
            for i, d := range scrDefs {
                s := screens[i]
                s.rows, s.cols, s.top, s.left = d[0], d[1], d[2], d[3]
                s.status = "draw"
            }
            return
        }
        scrKind, scrSizes, scrDefs = "H", nil, nil
    }
    total := scr.rows
    if scrKind != "H" {
        total = scr.cols - (n - 1)
    }
    sizes := append([]int(nil), scrSizes...)
    if len(sizes) == 0 {
        each := imax(1, total/n)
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
            sizes[i] = imax(1, total/n)
        }
        rest = imax(1, total-(n-1)*sizes[0])
    }
    sizes[n-1] = rest
    pos := 1
    for i := 0; i < n; i++ {
        s := screens[i]
        if scrKind == "H" {
            s.top, s.left, s.rows, s.cols = pos, 1, sizes[i], scr.cols
            pos += sizes[i]
        } else {
            s.top, s.left, s.rows, s.cols = 1, pos, scr.rows, sizes[i]
            pos += sizes[i] + 1
        }
        // (CMDLINE ON is the last two rows of each screen, as XEDIT has
        // it: the command line and the status area -- but side by side
        // only the last screen has a status area)
        if i == n-1 || scrKind == "H" {
            s.status = "draw"
        } else {
            s.status = "space"
        }
    }
}

// makeSibling is a new view of the same file as v, for another screen.
func makeSibling(v *View) *View {
    nv := *v
    nv.msgs = nil
    nv.cursor = nil
    nv.step = nil
    nv.sch = nil
    nv.aidpos = nil
    nv.aidscr = nil
    nv.aidfld = nil
    nv.prefixIn = nil
    nv.shown = nil // (its own, from its first layout)
    nv.tabs = append([]int(nil), v.tabs...)
    // (reserved, points, marks and pending stay shared: the file's)
    if v.colors != nil {
        nv.colors = copyColors(v.colors)
    }
    nv.misc = map[string]string{}
    for k, x := range v.misc {
        nv.misc[k] = x
    }
    nv.preserved = nil
    if v.ctl != nil {
        nv.ctl = map[byte]*CtlChar{}
        for k, d := range v.ctl {
            nv.ctl[k] = d
        }
    }
    v.fd.views = append(v.fd.views, &nv)
    return &nv
}

// dropView forgets view v.
func dropView(v *View) {
    for i, w := range v.fd.views {
        if w == v {
            v.fd.views = append(v.fd.views[:i:i], v.fd.views[i+1:]...)
            return
        }
    }
}

// inRing: is view v one of the ring's?
func inRing(v *View) bool {
    for _, w := range ring {
        if w == v {
            return true
        }
    }
    return false
}

// shownElsewhere: is a view of v's file shown in a screen other than i?
func shownElsewhere(v *View, i int) bool {
    for j := 1; j <= len(screens); j++ {
        if j != i && screens[j-1].view.fd == v.fd {
            return true
        }
    }
    return false
}

// viewShownElsewhere: is view v itself (not only its file) shown in a
// screen other than i?  (A view no screen shows, and not the ring's, is
// dropped.)
func viewShownElsewhere(v *View, i int) bool {
    for j := 1; j <= len(screens); j++ {
        if j != i && screens[j-1].view == v {
            return true
        }
    }
    return false
}

// handoffRing moves the ring slot of view u to another live screen
// displaying u's file when screen i stops showing u.
func handoffRing(i int, u *View) {
    if !inRing(u) {
        return
    }
    for j, s := range screens {
        if j+1 != i && s.view == u {
            return
        }
    }
    for j, s := range screens {
        if j+1 != i && s.view.fd == u.fd {
            ring[ringIndex(u)] = s.view
            return
        }
    }
}

// showInScreen shows view nv (a ring view) in screen i.
func showInScreen(i int, nv *View) {
    old := screens[i-1].view
    if old == nv {
        return
    }
    if shownElsewhere(nv, i) {
        nv = makeSibling(nv)
    }
    handoffRing(i, old)
    screens[i-1].view = nv
    if !inRing(old) && !viewShownElsewhere(old, i) {
        dropView(old)
    }
}

// closeScreen closes screen i.
func closeScreen(i int) {
    old := screens[i-1].view
    screens = append(screens[:i-1:i-1], screens[i:]...)
    if !inRing(old) && !viewShownElsewhere(old, 0) {
        dropView(old)
    }
    scrSizes = nil
    // (the current screen stays current, unless it is the one closed)
    if curScr > i {
        curScr--
    } else if curScr == i {
        curScr = imax(1, i-1)
    }
    curScr = imin(imax(1, curScr), len(screens))
    screensGeometry()
}

// curView is the current logical screen's view, or nil (no screen yet).
func curView() *View {
    if curScr < 1 || curScr > len(screens) {
        return nil
    }
    return screens[curScr-1].view
}

// viewAtCursor is the view of the logical screen the cursor is in (the
// current one if it is in none), or nil.
func viewAtCursor() *View {
    i := screenAt(scr.crow, scr.ccol)
    if i == 0 {
        i = curScr
    }
    if i < 1 || i > len(screens) {
        return nil
    }
    return screens[i-1].view
}

// screenAt is the screen holding position row, col, or 0.
func screenAt(row, col int) int {
    for i, s := range screens {
        if s.top <= row && row < s.top+s.rows && s.left <= col && col < s.left+s.cols {
            return i + 1
        }
    }
    return 0
}

// setScreen: SCReen n [Horizontal|Vertical] | SCReen Size r1 r2 ... |
// SCReen Width c1 c2 ...
func setScreen(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    a := upper(w[0])
    kind := "H"
    var sizes []int
    var defs [][4]int
    n := 0
    if abbrev(a, "DEFINE", 1) {
        // DEFINE lines cols row col ...: each screen as given, as XEDIT's
        // (16 at most, each 5 lines by 20 columns at least)
        if len(w) < 5 || (len(w)-1)%4 != 0 {
            return badOperand(v, strings.Join(w[1:], " "))
        }
        for i := 1; i < len(w); i += 4 {
            var d [4]int
            for j := 0; j < 4; j++ {
                k, ok := number(w[i+j])
                if !ok || k <= 0 {
                    return badOperand(v, w[i+j])
                }
                d[j] = k
            }
            defs = append(defs, d)
        }
        if len(defs) > 16 {
            return emsg(v, "Too many logical screens defined (16 at most)")
        }
        if why := screenDefsFit(defs); why != "" {
            return emsg(v, why)
        }
        return screensMake(v, len(defs), "D", nil, defs)
    }
    if abbrev(a, "SIZE", 1) || abbrev(a, "WIDTH", 1) {
        if a[0] == 'S' {
            kind = "H"
        } else {
            kind = "V"
        }
        sizes = []int{}
        for _, x := range w[1:] {
            k, ok := number(x)
            if !ok || k <= 0 {
                return badOperand(v, x)
            }
            sizes = append(sizes, k)
        }
        n = len(sizes)
    } else {
        k, ok := number(a)
        if !ok {
            return badOperand(v, w[0])
        }
        n = k
        if len(w) > 1 {
            a = upper(w[1])
            if abbrev(a, "HORIZONTAL", 1) {
                kind = "H"
            } else if abbrev(a, "VERTICAL", 1) {
                kind = "V"
            } else {
                return badOperand(v, w[1])
            }
        }
    }
    minsize := 7
    if kind != "H" {
        minsize = 20
    }
    if !(1 <= n && n <= 8) {
        return badOperand(v, itoa(n))
    }
    room := scr.rows
    if kind != "H" {
        room = scr.cols
    }
    if n*minsize > room {
        return emsg(v, "The screen is too small for "+itoa(n)+" screens")
    }
    for _, x := range sizes {
        if x < minsize {
            u := " rows"
            if kind != "H" {
                u = " columns"
            }
            return emsg(v, "Each screen needs at least "+itoa(minsize)+u)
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
            return emsg(v, "The sizes add up to more than the screen")
        }
    }
    return screensMake(v, n, kind, sizes, nil)
}

// screenDefsFit is why SCREEN DEFINE's screens defs cannot be (each lines
// by columns, at row, column): "" if they can -- each 5 by 20 at least,
// within the terminal, none over another.
func screenDefsFit(defs [][4]int) string {
    rows, cols := scr.rows, scr.cols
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
            return "Logical screens exceed the terminal's size (" + itoa(rows) + " by " + itoa(cols) + ")"
        }
        for _, e := range defs[:i] {
            if d[2] < e[2]+e[0] && e[2] < d[2]+d[0] && d[3] < e[3]+e[1] && e[3] < d[3]+d[1] {
                return "Logical screens overlap"
            }
        }
    }
    return ""
}

// screensMake makes n screens of the kind given (H, V, D) with sizes or
// defs, from view v's screen.
func screensMake(v *View, n int, kind string, sizes []int, defs [][4]int) (string, bool) {
    // (fewer screens: the one the command came from is kept -- SCREEN 1
    // leaves its file the only one shown -- in the place of the last one
    // kept if it is past it)
    if n < len(screens) && curScr > n {
        cur := screens[curScr-1]
        rest := append(screens[:curScr-1:curScr-1], screens[curScr:]...)
        screens = append(append(rest[:n-1:n-1], cur), rest[n-1:]...)
        curScr = n
    }
    for len(screens) > n {
        closeScreen(len(screens))
    }
    // (more: each new one shows the next file in the ring after this
    // one, round to the first; with one file, this one again)
    k, off := ringIndex(v), 0
    for len(screens) < n {
        off++
        var w *View
        if k >= 0 && len(ring) > 1 {
            if f := ring[(k+off)%len(ring)]; f.fd != v.fd {
                w = f
                if shownElsewhere(f, 0) {
                    w = makeSibling(f)
                }
            }
        }
        if w == nil {
            w = makeSibling(v)
        }
        screens = append(screens, &LScreen{view: w})
    }
    scrKind = kind
    scrSizes = sizes
    scrDefs = defs
    curScr = imin(curScr, len(screens))
    screensGeometry()
    return succeed()
}
