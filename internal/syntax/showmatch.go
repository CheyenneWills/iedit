// SET SHOWMATCH: every place in the file a string target
// matches -- as LOCATE would find it, honoring CASE, ARBCHAR, REGEX and
// ZONE -- shown in the color MATCH.
//
//	SET SHOWMATCH /text/ [& /more/ ...] | OFF
//
// Author: Cheyenne Wills (AI assisted by Claude)

package syntax

import (
    "iedit/internal/editor"
    "iedit/internal/utils"
)

// MatchRuns is color runs for what SET SHOWMATCH matches on the part of
// line l a field shows (columns col to col+ln-1).
func MatchRuns(v *editor.View, l, col, ln int) []editor.Run {
    if v.Showmatch == nil || l < editor.Firstl(v) || l > editor.Lastl(v) {
        return nil
    }
    line := v.Lt(l)
    var out []editor.Run
    for _, t := range v.Showmatch.Terms {
        if t.Negate || (t.Rx == nil && t.S == "") {
            continue
        }
        for from, k := 1, 0; from <= len(line)+1 && k < 1000; k++ {
            r, ok := editor.StrFind(v, line, t.Needle, from)
            if !ok {
                break
            }
            // (an empty match shows nothing: on past it -- a* matches
            // nothing before the aaa further on)
            if r.N == 0 {
                from = r.Col + 1
                continue
            }
            a, b := utils.Imax(r.Col, col), utils.Imin(r.Col+r.N, col+ln)
            if a < b {
                out = append(out, matchRun(v, l, a, b, col)...)
            }
            from = r.Col + r.N
        }
    }
    return out
}

// matchRun colors columns a to b-1 of line l (in a field from column
// col) as MATCH: its own color, or, with DEFAULT as its foreground, the
// line's own colors (syntax colors kept) with MATCH's background and
// attributes -- SET COLOR MATCH DEFAULT BOLD: the same colors, bold.
func matchRun(v *editor.View, l, a, b, col int) []editor.Run {
    mc := editor.ColorsOf(v)["MATCH"]
    if mc == nil {
        mc = editor.NewColor("DEFAULT", "NONE", false)
    }
    if mc.Name != "DEFAULT" {
        return []editor.Run{{Off: a - col + 1, N: b - a, Attr: editor.AreaAttr(v, "MATCH", false)}}
    }
    c := editor.ColorsOf(v)[editor.LineArea(v, l)]
    if c == nil {
        c = editor.NewColor("DEFAULT", "NONE", false)
    }
    // (MATCH's background and its BOLD, REVVIDEO, UNDERLINE or BLINK
    // over the line's own colors)
    c = c.Copy()
    if mc.Bg != "" {
        c.Bg = mc.Bg
    }
    if mc.Ext != "NONE" {
        c.Ext = mc.Ext
    }
    c.High = c.High || mc.High
    out := []editor.Run{{Off: a - col + 1, N: b - a, Attr: editor.ColorAttr(c, false)}}
    for _, r := range FieldRuns(v, l, a, b-a, "MATCH") {
        out = append(out, editor.Run{Off: r.Off + a - col, N: r.N, Attr: r.Attr})
    }
    return out
}
