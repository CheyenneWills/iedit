// Parsing and resolving targets.
//
// Target forms:
//
//	:n                absolute line number
//	n  +n  -n         displacement from the current line
//	*  +*  -*         End of File / Top of File
//	.name             a line named with SET POINT
//	[+|-] [~]/string/ [&|| [~]/string/ ...]
//	                  string expression; - searches backward, ~ (or ^
//	                  or the not sign) negates a term, & and | combine
//	                  terms left to right with no precedence.
//	`regex`           a regular expression
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

import (
    "regexp"
    "strings"

    "iedit/internal/utils"
)

// Target is a parsed target.
// TargetKind is what a target is: a line number (ABS), a number of lines
// from the current one (REL), a line's name (NAME), or strings to look
// for (STRING).
type TargetKind string

// The kinds of target.
const (
    tkAbs    TargetKind = "ABS"
    tkName   TargetKind = "NAME"
    tkRel    TargetKind = "REL"
    TkString TargetKind = "STRING"
)

type Target struct {
    Kind  TargetKind
    N     int    // ABS: line number; REL: displacement
    Star  bool   // REL: * (to the end in direction dir)
    Dir   int    // 1 forward, -1 backward
    Name  string // NAME: point name, in upper case
    Terms []*STerm
    Text  string // the target as written
}

// Needle is what a string search looks for: a string, or a regular
// expression.
type Needle struct {
    S     string
    Rx    *RxTerm
    Exact bool // matched as written: not CASE IGNORE, ARBCHAR, VARBLANK (ALTER)
}

func StrTerm(s string) Needle { return Needle{S: s} }

// STerm is a term of a string expression.
type STerm struct {
    Op     string // "" for the first term, else "&" or "|"
    Negate bool
    Needle
}

// RxTerm is a regular expression term.
type RxTerm struct {
    Src string
    // (compiled for a file's character set, as reFind needs them: from a
    // line's start, and from a column with the character before it;
    // each with and without CASE IGNORE)
    codec *Codec
    pats  [2][2]*regexp.Regexp
}

// TRes is a resolved target: line (0 = TOF, n+1 = EOF) and rc (0 found,
// 1 TOF or EOF reached, 2 not found).
type TRes struct {
    Line int
    Rc   int
}

// TRange is the lines a command processes, and the current line
// afterward with STAY OFF.
type TRange struct {
    First, Last int
    Stayline    int
}

// FindRes is where a string was found: column, length and the ARBCHAR
// gaps.
type FindRes struct {
    Col, N int
    Gaps   []string
}

var (
    TgtError  string
    tgtDelims utils.Cset
    TgtRxchar string
    TgtHex    *Codec
    TgtCodec  *Codec
)

// TgtFor sets up target scanning (tgtScan) for view v: its codec, its
// regular-expression character, and X'hh' strings with HEX ON.
func TgtFor(v *View) {
    TgtCodec = v.Codec
    TgtRxchar = v.Rxchar
    if v.Hex {
        TgtHex = v.Codec
    } else {
        TgtHex = nil
    }
}

func TgtInit() {
    tgtDelims = utils.Cs(" ").Union(utils.CsDigits).Union(utils.Cs("+-:.*")).Not()
    TgtRxchar = "`"
}

func RelTarget(n int) *Target { return &Target{Kind: tkRel, N: n, Dir: 1} }

// HexOperand: with SET HEX ON, a string operand X'hh...' is those
// characters; fails if its digits are not pairs of hexadecimal digits.
func HexOperand(s string) (string, bool) {
    if TgtHex == nil || len(s) < 3 || (s[0] != 'x' && s[0] != 'X') || s[1] != '\'' || s[len(s)-1] != '\'' {
        return s, true
    }
    h := s[2 : len(s)-1]
    if len(h)%2 != 0 || utils.HasAny(utils.CsHex.Not(), h) {
        return "", false
    }
    r := make([]byte, 0, len(h)/2)
    for i := 0; i < len(h); i += 2 {
        n, _ := utils.Integer("16r" + h[i:i+2])
        if TgtHex.Kind != "UTF8" && n == 255 && !TgtHex.Ff {
            return "", false
        }
        r = append(r, byte(n))
    }
    return DecodeOr(TgtHex, string(r)), true
}

// TgtNot matches a not sign as typed: ASCII ~ or ^, Latin-1 0xAC, or
// UTF-8 C2 AC.
func TgtNot(sc *utils.Scanner) bool {
    for _, n := range []string{"~", "^", "\xC2\xAC", "\xAC"} {
        if sc.Match(n) {
            return true
        }
    }
    return false
}

// TgtScan parses a target at the scanner's position, leaving it just
// after it.  On failure the position is unchanged and tgtError says why.
func TgtScan(sc *utils.Scanner) (*Target, bool) {
    p0 := sc.Pos
    sc.Blanks()
    dir := 1
    signed := false
    if sc.Match("-") {
        dir = -1
        signed = true
    } else if sc.Match("+") {
        signed = true
    }
    // (a sign may have blanks after it: + 3, - *)
    if signed {
        p := sc.Pos
        sc.Blanks()
        if !sc.AtEnd() && (utils.CsDigits.Has(sc.Peek()) || sc.Peek() == '*') {
            // the number (or *) after the blanks
        } else {
            sc.Pos = p
        }
    }
    {
        p := sc.Pos
        if d, ok := sc.Many(utils.CsDigits); ok {
            if n, ok := Number(d); ok {
                return &Target{Kind: tkRel, N: dir * n, Dir: dir, Text: utils.Sub(sc.S, p0, sc.Pos)}, true
            }
            sc.Pos = p
        }
    }
    if sc.Match("*") {
        return &Target{Kind: tkRel, Star: true, Dir: dir, Text: utils.Sub(sc.S, p0, sc.Pos)}, true
    }
    if !signed {
        if sc.Match(":") {
            if d, ok := sc.Many(utils.CsDigits); ok {
                if n, ok := Number(d); ok {
                    return &Target{Kind: tkAbs, N: n, Dir: 1, Text: utils.Sub(sc.S, p0, sc.Pos)}, true
                }
            }
            return tgtFail(sc, p0, "Invalid line number")
        }
        if sc.Match(".") {
            if name, ok := sc.Many(utils.CsLetters.Union(utils.CsDigits)); ok {
                return &Target{Kind: tkName, Dir: 1, Name: utils.Upper(name), Text: utils.Sub(sc.S, p0, sc.Pos)}, true
            }
            return tgtFail(sc, p0, "Invalid line name")
        }
    }

    // A string expression
    var terms []*STerm
    op := ""
    for {
        sc.Blanks()
        neg := false
        if TgtNot(sc) {
            neg = true
            sc.Blanks()
        }
        delim, ok := sc.Any(tgtDelims)
        if !ok {
            return tgtFail(sc, p0, "Invalid target")
        }
        if TgtRxchar != "" && delim == TgtRxchar {
            rx, ok := TgtRegex(sc)
            if !ok {
                return tgtFail(sc, p0, "Invalid regular expression")
            }
            terms = append(terms, &STerm{Op: op, Negate: neg, Needle: Needle{Rx: rx}})
        } else {
            s := sc.UptoOrEnd(utils.Cs(delim))
            sc.Match(delim)
            s, ok = HexOperand(s)
            if !ok {
                return tgtFail(sc, p0, "Invalid hexadecimal string")
            }
            terms = append(terms, &STerm{Op: op, Negate: neg, Needle: Needle{S: s}})
        }
        p := sc.Pos
        sc.Blanks()
        if o, ok := sc.Any(utils.Cs("&|")); ok {
            op = o
            continue
        }
        sc.Pos = p
        break
    }
    return &Target{Kind: TkString, Dir: dir, Terms: terms, Text: utils.Sub(sc.S, p0, sc.Pos)}, true
}

// TgtRegex parses the rest of a `regular expression`.
func TgtRegex(sc *utils.Scanner) (*RxTerm, bool) {
    q := TgtRxchar
    if q == "" {
        q = "`"
    }
    var s strings.Builder
    for !sc.AtEnd() && !sc.Match(q) {
        if sc.Match("\\") {
            if sc.Match(q) {
                s.WriteString(q)
            } else if sc.Match("t") {
                s.WriteString("\t")
            } else if c, ok := sc.Move(1); ok {
                s.WriteString("\\" + c)
            } else {
                s.WriteString("\\")
            }
        } else {
            c, _ := sc.Move(1)
            s.WriteString(c)
        }
    }
    if _, ok := RePat(TgtCodec, s.String(), false); !ok {
        return nil, false
    }
    return &RxTerm{Src: s.String()}, true
}

// RePat compiles a regular expression written in egrep's syntax with
// Perl's \w \W \s \S \d \D \b \B (as the IPL's regexp.icn takes it).
func RePat(cc *Codec, src string, fold bool) (*regexp.Regexp, bool) {
    var b strings.Builder
    if fold {
        b.WriteString("(?i)")
    }
    inClass := false
    for i := 0; i < len(src); i++ {
        c := src[i]
        if c == '\\' && i+1 < len(src) {
            d := src[i+1]
            i++
            switch {
            case strings.IndexByte("wWsSdDbB", d) >= 0 && !(inClass && (d == 'b' || d == 'B')):
                b.WriteByte('\\')
                b.WriteByte(d)
            case d == 't':
                b.WriteString("\\t")
            case d == 'n':
                b.WriteString("\\n")
            case d >= '1' && d <= '9':
                // back references are not supported
                return nil, false
            default:
                if d >= 128 {
                    b.WriteString(regexp.QuoteMeta(rxChar(cc, d)))
                } else {
                    b.WriteString(regexp.QuoteMeta(string(d)))
                }
            }
            continue
        }
        if inClass {
            if c == ']' {
                inClass = false
            }
            if c == '\\' {
                b.WriteString("\\\\")
                continue
            }
            // (a class by name, as egrep has them: [[:alpha:]])
            if c == '[' && i+1 < len(src) && src[i+1] == ':' {
                if k := strings.Index(src[i+2:], ":]"); k >= 0 {
                    b.WriteString(src[i : i+2+k+2])
                    i += 2 + k + 1
                    continue
                }
            }
            if c == '[' {
                b.WriteString("\\[")
                continue
            }
            if c >= 128 {
                b.WriteString(rxChar(cc, c))
                continue
            }
            b.WriteByte(c)
            continue
        }
        if c == '[' {
            inClass = true
            b.WriteByte(c)
            // a ] first (or after ^) is a member
            if i+1 < len(src) && src[i+1] == '^' {
                b.WriteByte('^')
                i++
            }
            if i+1 < len(src) && src[i+1] == ']' {
                b.WriteString("\\]")
                i++
            }
            continue
        }
        if c >= 128 {
            // an internal byte: the character it is (rxChar)
            b.WriteString(regexp.QuoteMeta(rxChar(cc, c)))
            continue
        }
        b.WriteByte(c)
    }
    re, err := regexp.Compile(b.String())
    if err != nil {
        return nil, false
    }
    re.Longest()
    return re, true
}

func HexByte(c byte) string {
    const d = "0123456789ABCDEF"
    return string([]byte{d[c>>4], d[c&15]})
}

func tgtFail(sc *utils.Scanner, p0 int, m string) (*Target, bool) {
    sc.Pos = p0
    TgtError = m + ": " + utils.From(sc.S, p0)
    return nil, false
}

// TgtStarts: is command line s an implicit LOCATE?
func TgtStarts(s string) bool {
    sc := utils.Scan(s)
    sc.Blanks()
    if !sc.AtEnd() && utils.Cs("/+-:.~^*").Union(utils.CsDigits).Has(sc.Peek()) {
        return true
    }
    if TgtNot(sc) {
        return true
    }
    if TgtRxchar != "" && sc.Match(TgtRxchar) {
        return true
    }
    return false
}

// tgtHasRegex: does target s (as it would be parsed) have a regular
// expression term?  (Such a target is searched for only with LOCATE, not
// typed alone as an implied LOCATE.)
func tgtHasRegex(s string) bool {
    if TgtRxchar == "" {
        return false
    }
    t, ok := TgtScan(utils.Scan(s))
    if !ok || t.Kind != TkString {
        // (one that does not parse: it starts with the lead-in, or LOCATE
        // says what is wrong)
        sc := utils.Scan(s)
        sc.Blanks()
        sc.Many(utils.Cs("+-~^"))
        return sc.Match(TgtRxchar)
    }
    for _, x := range t.Terms {
        if x.Rx != nil {
            return true
        }
    }
    return false
}

// TgtOptional: an optional target (default 1, the next line) and nothing
// after it.
func TgtOptional(v *View, sc *utils.Scanner) (*Target, bool) {
    sc.Blanks()
    if sc.AtEnd() {
        return RelTarget(1), true
    }
    t, ok := TgtScan(sc)
    if !ok {
        Emsg(v, TgtError)
        return nil, false
    }
    sc.Blanks()
    if !sc.AtEnd() {
        BadOperand(v, sc.TabEnd())
        return nil, false
    }
    return t, true
}

// TgtTwo: two targets (COPY, MOVE, MERGE, SET RANGE), and the blanks
// after them.
func TgtTwo(v *View, sc *utils.Scanner) (*Target, *Target, bool) {
    t1, ok := TgtScan(sc)
    if !ok {
        Emsg(v, TgtError)
        return nil, nil, false
    }
    t2, ok := TgtScan(sc)
    if !ok {
        if sc.AtEnd() {
            Emsg(v, "Missing operand(s)")
        } else {
            Emsg(v, TgtError)
        }
        return nil, nil, false
    }
    sc.Blanks()
    return t1, t2, true
}

// RangeOf is the lines a command processes for target t, or fails with
// "Target not found".
func RangeOf(v *View, t *Target) (*TRange, bool) {
    if r, ok := TargetRange(v, t); ok {
        return r, true
    }
    Emsg(v, "Target not found")
    return nil, false
}

// ScopeLines is the lines of range rg that are in scope.
func ScopeLines(v *View, rg *TRange) []int {
    var r []int
    for l := rg.First; l <= rg.Last; l++ {
        if InScope(v, l) {
            r = append(r, l)
        }
    }
    return r
}

// ScopeRuns is the lines of range rg in v's scope, as runs of lines
// next to each other: first and last of each.
func ScopeRuns(v *View, rg *TRange) [][2]int {
    var r [][2]int
    for l := rg.First; l <= rg.Last; l++ {
        if !InScope(v, l) {
            continue
        }
        if k := len(r); k > 0 && r[k-1][1] == l-1 {
            r[k-1][1] = l
        } else {
            r = append(r, [2]int{l, l})
        }
    }
    return r
}

// Range: SET RANGE limits the file to lines rangeLo..rangeHi.

func Tofl(v *View) int {
    if v.RangeLo != 0 {
        return v.RangeLo - 1
    }
    return 0
}

func Eofl(v *View) int {
    if v.RangeLo != 0 {
        return v.RangeHi + 1
    }
    return v.Nl() + 1
}

func Firstl(v *View) int { return Tofl(v) + 1 }

func Lastl(v *View) int { return Eofl(v) - 1 }

// Scope: which lines commands see

// InDisplay: is line l displayed?
func InDisplay(v *View, l int) bool {
    if l == Tofl(v) || l == Eofl(v) {
        return true
    }
    if l < 1 || l > v.Nl() {
        return false
    }
    s := v.Ln(l).Sel
    return v.DispLo <= s && (v.DispHi < 0 || s <= v.DispHi)
}

// InScope: should commands look at line l?
func InScope(v *View, l int) bool {
    return v.ScopeAll || InDisplay(v, l)
}

// NextInScope is the next line from l in direction dir that is in scope,
// stopping at Top or End of File.
func NextInScope(v *View, l, dir int) int {
    first := Tofl(v)
    last := Eofl(v)
    for {
        l += dir
        if l <= first {
            return first
        }
        if l >= last {
            return last
        }
        if InScope(v, l) {
            return l
        }
    }
}

// StepLines moves n lines (signed) from line l counting only lines in
// scope; rc 1 if Top or End of File was reached with lines still to go.
func StepLines(v *View, l, n int) (int, int) {
    dir := 1
    boundary := Eofl(v)
    if n < 0 {
        dir = -1
        boundary = Tofl(v)
    }
    if n < 0 {
        n = -n
    }
    for i := 0; i < n; i++ {
        if l == boundary {
            return l, 1
        }
        l = NextInScope(v, l, dir)
    }
    return l, 0
}

// Resolving targets

// TargetRange is the lines a command processes for target t.
func TargetRange(v *View, t *Target) (*TRange, bool) {
    r := FindTarget(v, t)
    if r.Rc == 2 {
        return nil, false
    }
    n := Lastl(v)
    toend := (t.Kind == tkRel && t.Star) || r.Rc == 1
    if r.Line >= v.Cur {
        first := utils.Imax(v.Cur, Firstl(v))
        last := utils.Imin(r.Line-1, n)
        stay := last
        if first > last {
            stay = v.Cur
        } else if toend {
            stay = Eofl(v)
        }
        return &TRange{first, last, stay}, true
    }
    first := utils.Imax(r.Line+1, Firstl(v))
    last := utils.Imin(v.Cur, n)
    stay := first
    if first > last {
        stay = v.Cur
    } else if toend {
        stay = Tofl(v)
    }
    return &TRange{first, last, stay}, true
}

// FindTarget is the line target t finds in view v and a return code: 0
// found, 1 Top or End of File reached (the line is then that), 2 not
// found (the line -1).
func FindTarget(v *View, t *Target) TRes {
    last := Eofl(v)
    switch t.Kind {
    case tkAbs:
        if t.N > last {
            return TRes{last, 1}
        }
        if t.N <= Tofl(v) {
            rc := 0
            if t.N < Tofl(v) {
                rc = 1
            }
            return TRes{Tofl(v), rc}
        }
        if !InScope(v, t.N) {
            return TRes{-1, 2}
        }
        return TRes{t.N, 0}
    case tkRel:
        if t.Star {
            if t.Dir > 0 {
                return TRes{last, 0}
            }
            return TRes{Tofl(v), 0}
        }
        l, rc := StepLines(v, v.Cur, t.N)
        return TRes{l, rc}
    case tkName:
        // (a name set on Top or End of File makes that line current,
        // as XEDIT's does)
        if l, ok := v.Points[t.Name]; ok && (l == Tofl(v) || l == Eofl(v) || Firstl(v) <= l && l <= Lastl(v) && InScope(v, l)) {
            return TRes{l, 0}
        }
        return TRes{-1, 2}
    case TkString:
        for _, l := range SearchOrder(v, t.Dir) {
            if InScope(v, l) && LineMatches(v, l, t.Terms) {
                return TRes{l, 0}
            }
        }
        return TRes{-1, 2}
    }
    return TRes{-1, 2}
}

// SearchOrder is the line numbers a string search examines.
func SearchOrder(v *View, dir int) []int {
    n := Lastl(v)
    f := Firstl(v)
    var r []int
    if dir > 0 {
        for l := v.Cur + 1; l <= n; l++ {
            r = append(r, l)
        }
        if v.Wrap {
            for l := f; l <= utils.Imin(v.Cur, n); l++ {
                r = append(r, l)
            }
        }
    } else {
        for l := utils.Imin(v.Cur-1, n); l >= f; l-- {
            r = append(r, l)
        }
        if v.Wrap {
            for l := n; l >= utils.Imax(v.Cur, f); l-- {
                r = append(r, l)
            }
        }
    }
    return r
}

// LineMatches: does the string expression terms match at line l?
func LineMatches(v *View, l int, terms []*STerm) bool {
    var text string
    spanned := false
    first := 0
    if v.SpanOn {
        for _, t := range terms {
            if t.Rx == nil {
                text = spanText(v, l, spanNeed(v, terms))
                spanned = true
                first = len(zonePart(v, v.Lt(l)))
                break
            }
        }
    }
    r := false
    for _, t := range terms {
        m := false
        if t.Rx != nil || !spanned {
            if _, ok := StrFind(v, v.Lt(l), t.Needle, 1); ok {
                m = true
            }
        } else if fr, ok := strFindIn(v, text, t.Needle, 0); (ok && fr.Col <= first) ||
            (t.S == "" && first == 0) {
            m = true
        }
        if t.Negate {
            m = !m
        }
        if t.Op == "" {
            r = m
        } else if t.Op == "&" {
            if !m {
                r = false
            }
        } else if m {
            r = true
        }
    }
    return r
}

// zonePart is the part of line inside the zone.
func zonePart(v *View, line string) string {
    zr := len(line)
    if v.ZoneR != 0 {
        zr = utils.Imin(v.ZoneR, len(line))
    }
    if v.ZoneL > zr {
        return ""
    }
    return utils.Sub(line, v.ZoneL, zr+1)
}

// spanText is line l and up to spanN - 1 following in-scope lines joined.
func spanText(v *View, l, need int) string {
    // (built once, not joined again and again; and, when a match is at
    // most need long, only as far as one starting in line l can reach --
    // with SPAN ON BLANK *, every line searched took the rest of the file)
    first := zonePart(v, v.Lt(l))
    var b strings.Builder
    b.WriteString(first)
    count := 1
    end := Lastl(v)
    for k := NextInScope(v, l, 1); k <= end && (v.SpanN == 0 || count < v.SpanN); k = NextInScope(v, k, 1) {
        if need >= 0 && b.Len() >= len(first)+need {
            break
        }
        count++
        if v.SpanBlank {
            b.WriteByte(' ')
        }
        b.WriteString(zonePart(v, v.Lt(k)))
    }
    return b.String()
}

// spanNeed is the longest a match of string terms can be, or -1 if
// there is no telling (ARBCHAR, VARBLANK).
func spanNeed(v *View, terms []*STerm) int {
    need := 0
    for _, t := range terms {
        if t.Rx != nil {
            continue
        }
        if v.Varblank || v.ArbOn && strings.Contains(t.S, v.ArbChar) {
            return -1
        }
        need = utils.Imax(need, len(t.S))
    }
    return need
}

// StrFind finds needle in line, honoring ZONE, CASE, ARBCHAR and
// VARBLANK, at or after column from (default 1: the start of the zone).
func StrFind(v *View, line string, nd Needle, frm int) (FindRes, bool) {
    if frm == 0 {
        frm = 1
    }
    if nd.Rx != nil && frm > v.ZoneL {
        return reFindFrom(v, line, nd.Rx, frm)
    }
    zl := utils.Imax(v.ZoneL, frm)
    zr := len(line)
    if v.ZoneR != 0 {
        zr = utils.Imin(v.ZoneR, len(line))
    }
    // (nothing is found past the zone's end: an empty string, or $
    // alone, would be found at every column on past the line)
    if zl > zr+1 {
        return FindRes{}, false
    }
    seg := ""
    if zl <= zr {
        seg = utils.Sub(line, zl, zr+1)
    }
    r, ok := strFindIn(v, seg, nd, 0)
    if !ok {
        return r, false
    }
    r.Col += zl - 1
    return r, true
}

// strFindIn is as strFind, but searching all of seg (no zone).
func strFindIn(v *View, seg string, nd Needle, frm int) (FindRes, bool) {
    if nd.Rx != nil {
        return ReFind(v, seg, nd.Rx, frm)
    }
    needle := nd.S
    arb := ""
    if v.ArbOn && !nd.Exact && strings.Contains(needle, v.ArbChar) {
        arb = v.ArbChar
    }
    folded, fneedle := seg, needle
    if v.CaseIgnore && !nd.Exact {
        folded = utils.Upper(seg)
        // (all but the ARBCHAR, which may be a lower case letter)
        if arb != "" {
            parts := strings.Split(needle, arb)
            for i := range parts {
                parts[i] = utils.Upper(parts[i])
            }
            fneedle = strings.Join(parts, arb)
        } else {
            fneedle = utils.Upper(needle)
        }
    }
    vb := v.Varblank && !nd.Exact && strings.Contains(needle, " ")
    if arb == "" && !vb {
        p := utils.Find(fneedle, folded, 1)
        if p == 0 {
            return FindRes{}, false
        }
        return FindRes{p, len(needle), nil}, true
    }
    r, spans, ok := PatFind(folded, fneedle, arb, vb)
    if !ok {
        return FindRes{}, false
    }
    if arb != "" {
        r.Gaps = arbGaps(seg, spans)
    }
    return r, true
}

type patEl struct {
    kind string // "L", "A", "B"
    lit  string
}

// PatFind is general string matching: literal pieces, arb (matching
// zero or more characters) and, with vb, blank runs.  The leftmost,
// shortest match.
func PatFind(s, needle, arb string, vb bool) (FindRes, [][2]int, bool) {
    el := patCompile(needle, arb, vb)
    // (where element k cannot match from column i is the same whatever
    // came before it: found once, it is not tried again -- from any start)
    failed := make([][]bool, len(el)+1)
    for k := range failed {
        failed[k] = make([]bool, len(s)+2)
    }
    for i := 1; i <= len(s)+1; i++ {
        var res FindRes
        var spans [][2]int
        found := false
        patMatch(s, el, 0, i, nil, failed, func(end int, sp [][2]int) bool {
            res = FindRes{i, end - i, nil}
            spans = sp
            found = true
            return true
        })
        if found {
            return res, spans, true
        }
    }
    return FindRes{}, nil, false
}

// patBlanks takes a run of blanks, with VARBLANK ON (vb) only: with it
// OFF they are as any other character.
func patBlanks(sc *utils.Scanner, vb bool) (string, bool) {
    if !vb {
        return "", false
    }
    return sc.Many(utils.CsBlank)
}

// patCompile breaks needle into the pieces patFind matches: literal text
// (L), the arbitrary character arb's matches (A), and with vb (VARBLANK)
// runs of blanks (B).
func patCompile(needle, arb string, vb bool) []patEl {
    var el []patEl
    lit := ""
    sc := utils.Scan(needle)
    for !sc.AtEnd() {
        if arb != "" && sc.Match(arb) {
            if lit != "" {
                el = append(el, patEl{"L", lit})
            }
            lit = ""
            el = append(el, patEl{"A", ""})
        } else if _, ok := patBlanks(sc, vb); ok {
            if lit != "" {
                el = append(el, patEl{"L", lit})
            }
            lit = ""
            el = append(el, patEl{"B", ""})
        } else {
            c, _ := sc.Move(1)
            lit += c
        }
    }
    if lit != "" {
        el = append(el, patEl{"L", lit})
    }
    return el
}

// patMatch generates matches of el[k:] in s starting at i, shortest
// first, calling yield(end, spans) until it returns true.
func patMatch(s string, el []patEl, k, i int, spans [][2]int, failed [][]bool, yield func(int, [][2]int) bool) bool {
    if k >= len(el) {
        return yield(i, spans)
    }
    if failed[k][i] {
        return false
    }
    if patMatch1(s, el, k, i, spans, failed, yield) {
        return true
    }
    failed[k][i] = true
    return false
}

// patMatch1 matches pattern pieces el from piece k against s at position
// i, calling yield with each end and the spans the pieces took; failed
// remembers where piece k cannot match, so no place is tried twice.
func patMatch1(s string, el []patEl, k, i int, spans [][2]int, failed [][]bool, yield func(int, [][2]int) bool) bool {
    e := el[k]
    switch e.kind {
    case "L":
        if r, ok := utils.SubnOK(s, i, len(e.lit)); ok && r == e.lit {
            return patMatch(s, el, k+1, i+len(e.lit), spans, failed, yield)
        }
    case "B":
        if j := utils.Many(utils.CsBlank, s, i); j > 0 {
            return patMatch(s, el, k+1, j, spans, failed, yield)
        }
    case "A":
        for j := i; j <= len(s)+1; j++ {
            sp := append(append([][2]int(nil), spans...), [2]int{i, j})
            if patMatch(s, el, k+1, j, sp, failed, yield) {
                return true
            }
        }
    }
    return false
}

// arbGaps turns match spans into the gap strings, taken from s.
func arbGaps(s string, spans [][2]int) []string {
    gaps := []string{}
    for _, sp := range spans {
        gaps = append(gaps, utils.Sub(s, sp[0], sp[1]))
    }
    return gaps
}

// reFindFrom is as strFind for regular expression rx, from column frm.
func reFindFrom(v *View, line string, rx *RxTerm, frm int) (FindRes, bool) {
    zl := v.ZoneL
    zr := len(line)
    if v.ZoneR != 0 {
        zr = utils.Imin(v.ZoneR, len(line))
    }
    seg := ""
    if zl <= zr {
        seg = utils.Sub(line, zl, zr+1)
    }
    c := frm - zl + 1
    for {
        r, ok := ReFind(v, seg, rx, c)
        if !ok {
            return r, false
        }
        if r.Col >= c {
            r.Col += zl - 1
            return r, true
        }
        c = r.Col + 1
    }
}

// rxChar is the character internal byte b (128-255) is matched as: the
// one it stands for in the file's character set; one of the Unicode's
// private ones for a byte that stands for none (in BYTES, say), which
// matches only that byte.
func rxChar(c *Codec, b byte) string {
    if c != nil {
        switch c.Kind {
        case "UTF8":
            if u, ok := c.Dec[b]; ok {
                return u
            }
        case "LATIN1":
            return string(rune(b))
        }
    }
    return string(rune(0xF700 + int(b)))
}

// rxPats are rx compiled for v's file: from the start of a line, and
// from a column (matched from the character before it, "(?s:.)(...)"),
// for CASE IGNORE as v has it.
func rxPats(v *View, rx *RxTerm) (*regexp.Regexp, *regexp.Regexp) {
    if rx.codec != v.Codec {
        rx.codec, rx.pats = v.Codec, [2][2]*regexp.Regexp{}
    }
    f := 0
    if v.CaseIgnore {
        f = 1
    }
    if rx.pats[f][0] == nil {
        p, ok := RePat(v.Codec, rx.Src, f == 1)
        if !ok {
            return nil, nil
        }
        c, err := regexp.Compile("(?s:.)(" + p.String() + ")")
        if err != nil {
            return nil, nil
        }
        c.Longest()
        rx.pats[f] = [2]*regexp.Regexp{p, c}
    }
    return rx.pats[f][0], rx.pats[f][1]
}

// ReFind finds regular expression rx in seg: the leftmost (longest)
// match at or after column frm (default 1).  The line is matched as the
// characters it holds (rxChar), a tab as one: its TAB_FILL bytes are left
// out, and the columns mapped back.  From a column after the first, what
// is before it still counts: ^ does not match there, and \b sees the
// character before.
func ReFind(v *View, seg string, rx *RxTerm, frm int) (FindRes, bool) {
    from0, fromc := rxPats(v, rx)
    if from0 == nil {
        return FindRes{}, false
    }
    // the characters, with the byte each starts at and its column
    var u strings.Builder
    var at, cols []int
    tabs := v.Fd.Tabsin != 0
    for i := 1; i <= len(seg); i++ {
        b := seg[i-1]
        if b == TAB_FILL_B && tabs {
            continue
        }
        at = append(at, u.Len())
        cols = append(cols, i)
        if b < 128 {
            u.WriteByte(b)
        } else {
            u.WriteString(rxChar(v.Codec, b))
        }
    }
    at = append(at, u.Len())
    cols = append(cols, len(seg)+1)
    s := u.String()
    if frm < 1 {
        frm = 1
    }
    k := 0 // the first character at or after frm
    for k < len(cols)-1 && cols[k] < frm {
        k++
    }
    if frm > len(seg)+1 {
        return FindRes{}, false
    }
    var st, en int
    if k == 0 {
        loc := from0.FindStringIndex(s)
        if loc == nil {
            return FindRes{}, false
        }
        st, en = loc[0], loc[1]
    } else {
        base := at[k-1]
        loc := fromc.FindStringSubmatchIndex(s[base:])
        if loc == nil {
            return FindRes{}, false
        }
        st, en = base+loc[2], base+loc[3]
    }
    // byte offsets back to columns
    idx := func(off int) int {
        lo, hi := 0, len(at)-1
        for lo < hi {
            m := (lo + hi) / 2
            if at[m] < off {
                lo = m + 1
            } else {
                hi = m
            }
        }
        return lo
    }
    c := cols[idx(st)]
    return FindRes{c, cols[idx(en)] - c, nil}, true
}
