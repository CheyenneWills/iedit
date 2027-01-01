// A field's color runs, from its line's tokens.

package syntax

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// Display

// FieldRuns is the color runs for the part of line l a field shows
// (columns col to col + len - 1), in area's colors.
func FieldRuns(v *editor.View, l, col, ln int, area string) []editor.Run {
    r, ok := Runs(v, l)
    if !ok {
        if !v.Fd.SynAuto {
            return nil
        }
        r = nil
    }
    if l < 1 || l > v.Nl() {
        return nil
    }
    line := v.Ln(l)
    if !editor.LspSemOff {
        // a line #if leaves out is all in the INACTIVE color
        if line.Inact && col <= len(line.Text) && editor.ColorsOf(v)["INACTIVE"] != nil {
            return []editor.Run{{Off: 1, N: utils.Imin(ln, len(line.Text)-col+1), Attr: OverAttr(v, editor.ColorsOf(v)["INACTIVE"], area)}}
        }
        for _, x := range line.Sem {
            if editor.Syncolors[x.Attr] != nil || editor.SynDefcolors[x.Attr] != nil {
                r = append(r, SynRun{x.Off, x.N, x.Attr})
            }
        }
    }
    var out []editor.Run
    for _, x := range r {
        a := utils.Imax(x.Col, col)
        b := utils.Imin(x.Col+x.N, col+ln)
        if a < b {
            out = append(out, editor.Run{Off: a - col + 1, N: b - a, Attr: Attr(v, x.Cls, area)})
        }
    }
    return out
}

// Attr is the SGR attributes for syntax class cls in area: its SET
// SYNCOLOR color, else the one its grammar file gives it, else area's
// own.
func Attr(v *editor.View, cls, area string) string {
    if c := editor.Syncolors[cls]; c != nil {
        return OverAttr(v, c, area)
    }
    if c := editor.SynDefcolors[cls]; c != nil {
        return OverAttr(v, c, area)
    }
    return editor.AreaAttr(v, area, false)
}

// OverAttr is the SGR attributes for color c over area: c, on area's
// background if c has none of its own.
func OverAttr(v *editor.View, c *editor.Color, area string) string {
    if c == nil {
        c = editor.NewColor("DEFAULT", "NONE", false)
    }
    c = c.Copy()
    if c.Bg == "" && editor.ColorsOf(v)[area] != nil {
        c.Bg = editor.ColorsOf(v)[area].Bg
    }
    return editor.ColorAttr(c, false)
}

// balPairs is the openers and their closers (closes[i] closes opens[i])
// of a bal() argument: "([{}])" is ( ), [ ], { }.
func balPairs(pairs string) (string, string) {
    n := len(pairs) / 2
    opens := pairs[:n]
    b := []byte(pairs[n:])
    for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
        b[i], b[j] = b[j], b[i]
    }
    return opens, string(b)
}

// balCheck is what is wrong with a bal() argument, or "".
func balCheck(pairs string) string {
    if len(pairs) < 2 || len(pairs)%2 != 0 {
        return "the brackets in pairs: openers, then their closers (\"([{}])\")"
    }
    seen := map[byte]bool{}
    for i := 0; i < len(pairs); i++ {
        if seen[pairs[i]] {
            return "each bracket once: " + pairs
        }
        seen[pairs[i]] = true
    }
    return ""
}

// balGroup is the place after the group opened at position q of s (a
// closer of the same kind, with what is between nested rightly).
func balGroup(s string, q int, opens, closes string) (int, bool) {
    var stack []byte
    for i := q; i <= len(s); i++ {
        c := s[i-1]
        if k := strings.IndexByte(opens, c); k >= 0 {
            stack = append(stack, closes[k])
        } else if strings.IndexByte(closes, c) >= 0 {
            if len(stack) == 0 || stack[len(stack)-1] != c {
                return 0, false
            }
            stack = stack[:len(stack)-1]
            if len(stack) == 0 {
                return i + 1, true
            }
        }
    }
    return 0, false
}

// Of is file fd's grammar, or nil.
func Of(fd *editor.FData) *Syntax {
    s, _ := fd.Syntax.(*Syntax)
    return s
}

// synSet makes s file fd's grammar (nil: none).
func synSet(fd *editor.FData, s *Syntax) {
    if s == nil {
        fd.Syntax = nil
        return
    }
    fd.Syntax = s
}

// FileGrammar is the grammar for a file named name, whose first line is
// first (if hasFirst), as FData keeps it: nil if there is none.
func FileGrammar(name, first string, hasFirst bool) any {
    if s := For(name, first, hasFirst); s != nil {
        return s
    }
    return nil
}
