// SET SHOWMATCH: every place in the file a string target
// matches -- as LOCATE would find it, honoring CASE, ARBCHAR, REGEX and
// ZONE -- shown in the color MATCH.
//
//	SET SHOWMATCH /text/ [& /more/ ...] | OFF
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

// setShowmatch: SET SHOWMATCH target | OFF.
func setShowmatch(v *View, s string) (string, bool) {
    if t := trimBoth(s); t == "" {
        return missingOperand(v)
    } else if upper(t) == "OFF" {
        v.showmatch = nil
        return succeed()
    }
    sc := scan(s)
    sc.Blanks()
    t, ok := tgtScan(sc)
    if !ok || t.kind != tkString {
        return badOperand(v, s)
    }
    sc.Blanks()
    if !sc.AtEnd() {
        return badOperand(v, s)
    }
    v.showmatch = t
    return succeed()
}

// qShowmatch: QUERY SHOWMATCH.
func qShowmatch(v *View, a string) (*QRes, bool) {
    if v.showmatch == nil {
        return qr("SHOWMATCH", "OFF")
    }
    return qr("SHOWMATCH", toUTF8(v, v.showmatch.text))
}

// matchRuns is color runs for what SET SHOWMATCH matches on the part of
// line l a field shows (columns col to col+ln-1).
func matchRuns(v *View, l, col, ln int) []Run {
    if v.showmatch == nil || l < firstl(v) || l > lastl(v) {
        return nil
    }
    line := v.lt(l)
    var out []Run
    for _, t := range v.showmatch.terms {
        if t.negate || (t.rx == nil && t.s == "") {
            continue
        }
        for from, k := 1, 0; from <= len(line)+1 && k < 1000; k++ {
            r, ok := strFind(v, line, t.Needle, from)
            if !ok || r.n == 0 {
                break
            }
            a, b := imax(r.col, col), imin(r.col+r.n, col+ln)
            if a < b {
                out = append(out, matchRun(v, l, a, b, col)...)
            }
            from = r.col + r.n
        }
    }
    return out
}

// matchRun colors columns a to b-1 of line l (in a field from column
// col) as MATCH: its own color, or, with DEFAULT as its foreground, the
// line's own colors (syntax colors kept) with MATCH's background and
// attributes -- SET COLOR MATCH DEFAULT BOLD: the same colors, bold.
func matchRun(v *View, l, a, b, col int) []Run {
    mc := colorsOf(v)["MATCH"]
    if mc == nil {
        mc = color("DEFAULT", "NONE", false)
    }
    if mc.name != "DEFAULT" {
        return []Run{{a - col + 1, b - a, areaAttr(v, "MATCH", false)}}
    }
    c := colorsOf(v)[lineArea(v, l)]
    if c == nil {
        c = color("DEFAULT", "NONE", false)
    }
    // (MATCH's background and its BOLD, REVVIDEO, UNDERLINE or BLINK
    // over the line's own colors)
    c = c.copy()
    if mc.bg != "" {
        c.bg = mc.bg
    }
    if mc.ext != "NONE" {
        c.ext = mc.ext
    }
    c.high = c.high || mc.high
    out := []Run{{a - col + 1, b - a, colorAttr(c, false)}}
    for _, r := range synFieldRuns(v, l, a, b-a, "MATCH") {
        out = append(out, Run{r.off + a - col, r.n, r.attr})
    }
    return out
}
