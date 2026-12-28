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

package main

import (
    "regexp"
    "strings"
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
    tkString TargetKind = "STRING"
)

type Target struct {
    kind  TargetKind
    n     int    // ABS: line number; REL: displacement
    star  bool   // REL: * (to the end in direction dir)
    dir   int    // 1 forward, -1 backward
    name  string // NAME: point name, in upper case
    terms []*STerm
    text  string // the target as written
}

// Needle is what a string search looks for: a string, or a regular
// expression.
type Needle struct {
    s     string
    rx    *RxTerm
    exact bool // matched as written: not CASE IGNORE, ARBCHAR, VARBLANK (ALTER)
}

func strTerm(s string) Needle { return Needle{s: s} }

// STerm is a term of a string expression.
type STerm struct {
    op     string // "" for the first term, else "&" or "|"
    negate bool
    Needle
}

// RxTerm is a regular expression term.
type RxTerm struct {
    src string
    // (compiled for a file's character set, as reFind needs them: from a
    // line's start, and from a column with the character before it;
    // each with and without CASE IGNORE)
    codec *Codec
    pats  [2][2]*regexp.Regexp
}

// TRes is a resolved target: line (0 = TOF, n+1 = EOF) and rc (0 found,
// 1 TOF or EOF reached, 2 not found).
type TRes struct {
    line int
    rc   int
}

// TRange is the lines a command processes, and the current line
// afterward with STAY OFF.
type TRange struct {
    first, last int
    stayline    int
}

// FindRes is where a string was found: column, length and the ARBCHAR
// gaps.
type FindRes struct {
    col, n int
    gaps   []string
}

var (
    tgtError  string
    tgtDelims Cset
    tgtRxchar string
    tgtHex    *Codec
    tgtCodec  *Codec
)

// tgtFor sets up target scanning (tgtScan) for view v: its codec, its
// regular-expression character, and X'hh' strings with HEX ON.
func tgtFor(v *View) {
    tgtCodec = v.codec
    tgtRxchar = v.rxchar
    if v.hex {
        tgtHex = v.codec
    } else {
        tgtHex = nil
    }
}

func tgtInit() {
    tgtDelims = cs(" ").Union(csDigits).Union(cs("+-:.*")).Not()
    tgtRxchar = "`"
}

func relTarget(n int) *Target { return &Target{kind: tkRel, n: n, dir: 1} }

// hexOperand: with SET HEX ON, a string operand X'hh...' is those
// characters; fails if its digits are not pairs of hexadecimal digits.
func hexOperand(s string) (string, bool) {
    if tgtHex == nil || len(s) < 3 || (s[0] != 'x' && s[0] != 'X') || s[1] != '\'' || s[len(s)-1] != '\'' {
        return s, true
    }
    h := s[2 : len(s)-1]
    if len(h)%2 != 0 || hasAny(csHex.Not(), h) {
        return "", false
    }
    r := make([]byte, 0, len(h)/2)
    for i := 0; i < len(h); i += 2 {
        n, _ := integer("16r" + h[i:i+2])
        if tgtHex.kind != "UTF8" && n == 255 && !tgtHex.ff {
            return "", false
        }
        r = append(r, byte(n))
    }
    return decodeOr(tgtHex, string(r)), true
}

// tgtNot matches a not sign as typed: ASCII ~ or ^, Latin-1 0xAC, or
// UTF-8 C2 AC.
func tgtNot(sc *Scanner) bool {
    for _, n := range []string{"~", "^", "\xC2\xAC", "\xAC"} {
        if sc.Match(n) {
            return true
        }
    }
    return false
}

// tgtScan parses a target at the scanner's position, leaving it just
// after it.  On failure the position is unchanged and tgtError says why.
func tgtScan(sc *Scanner) (*Target, bool) {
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
        if !sc.AtEnd() && (csDigits.Has(sc.Peek()) || sc.Peek() == '*') {
            // the number (or *) after the blanks
        } else {
            sc.Pos = p
        }
    }
    {
        p := sc.Pos
        if d, ok := sc.Many(csDigits); ok {
            if n, ok := number(d); ok {
                return &Target{kind: tkRel, n: dir * n, dir: dir, text: sub(sc.S, p0, sc.Pos)}, true
            }
            sc.Pos = p
        }
    }
    if sc.Match("*") {
        return &Target{kind: tkRel, star: true, dir: dir, text: sub(sc.S, p0, sc.Pos)}, true
    }
    if !signed {
        if sc.Match(":") {
            if d, ok := sc.Many(csDigits); ok {
                if n, ok := number(d); ok {
                    return &Target{kind: tkAbs, n: n, dir: 1, text: sub(sc.S, p0, sc.Pos)}, true
                }
            }
            return tgtFail(sc, p0, "Invalid line number")
        }
        if sc.Match(".") {
            if name, ok := sc.Many(csLetters.Union(csDigits)); ok {
                return &Target{kind: tkName, dir: 1, name: upper(name), text: sub(sc.S, p0, sc.Pos)}, true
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
        if tgtNot(sc) {
            neg = true
            sc.Blanks()
        }
        delim, ok := sc.Any(tgtDelims)
        if !ok {
            return tgtFail(sc, p0, "Invalid target")
        }
        if tgtRxchar != "" && delim == tgtRxchar {
            rx, ok := tgtRegex(sc)
            if !ok {
                return tgtFail(sc, p0, "Invalid regular expression")
            }
            terms = append(terms, &STerm{op: op, negate: neg, Needle: Needle{rx: rx}})
        } else {
            s := sc.UptoOrEnd(cs(delim))
            sc.Match(delim)
            s, ok = hexOperand(s)
            if !ok {
                return tgtFail(sc, p0, "Invalid hexadecimal string")
            }
            terms = append(terms, &STerm{op: op, negate: neg, Needle: Needle{s: s}})
        }
        p := sc.Pos
        sc.Blanks()
        if o, ok := sc.Any(cs("&|")); ok {
            op = o
            continue
        }
        sc.Pos = p
        break
    }
    return &Target{kind: tkString, dir: dir, terms: terms, text: sub(sc.S, p0, sc.Pos)}, true
}

// tgtRegex parses the rest of a `regular expression`.
func tgtRegex(sc *Scanner) (*RxTerm, bool) {
    q := tgtRxchar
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
    if _, ok := rePat(tgtCodec, s.String(), false); !ok {
        return nil, false
    }
    return &RxTerm{src: s.String()}, true
}

// rePat compiles a regular expression written in egrep's syntax with
// Perl's \w \W \s \S \d \D \b \B (as the IPL's regexp.icn takes it).
func rePat(cc *Codec, src string, fold bool) (*regexp.Regexp, bool) {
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

func hexByte(c byte) string {
    const d = "0123456789ABCDEF"
    return string([]byte{d[c>>4], d[c&15]})
}

func tgtFail(sc *Scanner, p0 int, m string) (*Target, bool) {
    sc.Pos = p0
    tgtError = m + ": " + from(sc.S, p0)
    return nil, false
}

// tgtStarts: is command line s an implicit LOCATE?
func tgtStarts(s string) bool {
    sc := scan(s)
    sc.Blanks()
    if !sc.AtEnd() && cs("/+-:.~^*").Union(csDigits).Has(sc.Peek()) {
        return true
    }
    if tgtNot(sc) {
        return true
    }
    if tgtRxchar != "" && sc.Match(tgtRxchar) {
        return true
    }
    return false
}

// tgtHasRegex: does target s (as it would be parsed) have a regular
// expression term?  (Such a target is searched for only with LOCATE, not
// typed alone as an implied LOCATE.)
func tgtHasRegex(s string) bool {
    if tgtRxchar == "" {
        return false
    }
    t, ok := tgtScan(scan(s))
    if !ok || t.kind != tkString {
        // (one that does not parse: it starts with the lead-in, or LOCATE
        // says what is wrong)
        sc := scan(s)
        sc.Blanks()
        sc.Many(cs("+-~^"))
        return sc.Match(tgtRxchar)
    }
    for _, x := range t.terms {
        if x.rx != nil {
            return true
        }
    }
    return false
}

// tgtOptional: an optional target (default 1, the next line) and nothing
// after it.
func tgtOptional(v *View, sc *Scanner) (*Target, bool) {
    sc.Blanks()
    if sc.AtEnd() {
        return relTarget(1), true
    }
    t, ok := tgtScan(sc)
    if !ok {
        emsg(v, tgtError)
        return nil, false
    }
    sc.Blanks()
    if !sc.AtEnd() {
        badOperand(v, sc.TabEnd())
        return nil, false
    }
    return t, true
}

// tgtTwo: two targets (COPY, MOVE, MERGE, SET RANGE), and the blanks
// after them.
func tgtTwo(v *View, sc *Scanner) (*Target, *Target, bool) {
    t1, ok := tgtScan(sc)
    if !ok {
        emsg(v, tgtError)
        return nil, nil, false
    }
    t2, ok := tgtScan(sc)
    if !ok {
        if sc.AtEnd() {
            emsg(v, "Missing operand(s)")
        } else {
            emsg(v, tgtError)
        }
        return nil, nil, false
    }
    sc.Blanks()
    return t1, t2, true
}

// rangeOf is the lines a command processes for target t, or fails with
// "Target not found".
func rangeOf(v *View, t *Target) (*TRange, bool) {
    if r, ok := targetRange(v, t); ok {
        return r, true
    }
    emsg(v, "Target not found")
    return nil, false
}

// scopeLines is the lines of range rg that are in scope.
func scopeLines(v *View, rg *TRange) []int {
    var r []int
    for l := rg.first; l <= rg.last; l++ {
        if inScope(v, l) {
            r = append(r, l)
        }
    }
    return r
}

// scopeRuns is the lines of range rg in v's scope, as runs of lines
// next to each other: first and last of each.
func scopeRuns(v *View, rg *TRange) [][2]int {
    var r [][2]int
    for l := rg.first; l <= rg.last; l++ {
        if !inScope(v, l) {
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

func tofl(v *View) int {
    if v.rangeLo != 0 {
        return v.rangeLo - 1
    }
    return 0
}

func eofl(v *View) int {
    if v.rangeLo != 0 {
        return v.rangeHi + 1
    }
    return v.nl() + 1
}

func firstl(v *View) int { return tofl(v) + 1 }

func lastl(v *View) int { return eofl(v) - 1 }

// Scope: which lines commands see

// inDisplay: is line l displayed?
func inDisplay(v *View, l int) bool {
    if l == tofl(v) || l == eofl(v) {
        return true
    }
    if l < 1 || l > v.nl() {
        return false
    }
    s := v.ln(l).sel
    return v.dispLo <= s && (v.dispHi < 0 || s <= v.dispHi)
}

// inScope: should commands look at line l?
func inScope(v *View, l int) bool {
    return v.scopeAll || inDisplay(v, l)
}

// nextInScope is the next line from l in direction dir that is in scope,
// stopping at Top or End of File.
func nextInScope(v *View, l, dir int) int {
    first := tofl(v)
    last := eofl(v)
    for {
        l += dir
        if l <= first {
            return first
        }
        if l >= last {
            return last
        }
        if inScope(v, l) {
            return l
        }
    }
}

// stepLines moves n lines (signed) from line l counting only lines in
// scope; rc 1 if Top or End of File was reached with lines still to go.
func stepLines(v *View, l, n int) (int, int) {
    dir := 1
    boundary := eofl(v)
    if n < 0 {
        dir = -1
        boundary = tofl(v)
    }
    if n < 0 {
        n = -n
    }
    for i := 0; i < n; i++ {
        if l == boundary {
            return l, 1
        }
        l = nextInScope(v, l, dir)
    }
    return l, 0
}

// Resolving targets

// targetRange is the lines a command processes for target t.
func targetRange(v *View, t *Target) (*TRange, bool) {
    r := findTarget(v, t)
    if r.rc == 2 {
        return nil, false
    }
    n := lastl(v)
    toend := (t.kind == tkRel && t.star) || r.rc == 1
    if r.line >= v.cur {
        first := imax(v.cur, firstl(v))
        last := imin(r.line-1, n)
        stay := last
        if first > last {
            stay = v.cur
        } else if toend {
            stay = eofl(v)
        }
        return &TRange{first, last, stay}, true
    }
    first := imax(r.line+1, firstl(v))
    last := imin(v.cur, n)
    stay := first
    if first > last {
        stay = v.cur
    } else if toend {
        stay = tofl(v)
    }
    return &TRange{first, last, stay}, true
}

// findTarget is the line target t finds in view v and a return code: 0
// found, 1 Top or End of File reached (the line is then that), 2 not
// found (the line -1).
func findTarget(v *View, t *Target) TRes {
    last := eofl(v)
    switch t.kind {
    case tkAbs:
        if t.n > last {
            return TRes{last, 1}
        }
        if t.n <= tofl(v) {
            rc := 0
            if t.n < tofl(v) {
                rc = 1
            }
            return TRes{tofl(v), rc}
        }
        if !inScope(v, t.n) {
            return TRes{-1, 2}
        }
        return TRes{t.n, 0}
    case tkRel:
        if t.star {
            if t.dir > 0 {
                return TRes{last, 0}
            }
            return TRes{tofl(v), 0}
        }
        l, rc := stepLines(v, v.cur, t.n)
        return TRes{l, rc}
    case tkName:
        // (a name set on Top or End of File makes that line current,
        // as XEDIT's does)
        if l, ok := v.points[t.name]; ok && (l == tofl(v) || l == eofl(v) || firstl(v) <= l && l <= lastl(v) && inScope(v, l)) {
            return TRes{l, 0}
        }
        return TRes{-1, 2}
    case tkString:
        for _, l := range searchOrder(v, t.dir) {
            if inScope(v, l) && lineMatches(v, l, t.terms) {
                return TRes{l, 0}
            }
        }
        return TRes{-1, 2}
    }
    return TRes{-1, 2}
}

// searchOrder is the line numbers a string search examines.
func searchOrder(v *View, dir int) []int {
    n := lastl(v)
    f := firstl(v)
    var r []int
    if dir > 0 {
        for l := v.cur + 1; l <= n; l++ {
            r = append(r, l)
        }
        if v.wrap {
            for l := f; l <= imin(v.cur, n); l++ {
                r = append(r, l)
            }
        }
    } else {
        for l := imin(v.cur-1, n); l >= f; l-- {
            r = append(r, l)
        }
        if v.wrap {
            for l := n; l >= imax(v.cur, f); l-- {
                r = append(r, l)
            }
        }
    }
    return r
}

// lineMatches: does the string expression terms match at line l?
func lineMatches(v *View, l int, terms []*STerm) bool {
    var text string
    spanned := false
    first := 0
    if v.spanOn {
        for _, t := range terms {
            if t.rx == nil {
                text = spanText(v, l, spanNeed(v, terms))
                spanned = true
                first = len(zonePart(v, v.lt(l)))
                break
            }
        }
    }
    r := false
    for _, t := range terms {
        m := false
        if t.rx != nil || !spanned {
            if _, ok := strFind(v, v.lt(l), t.Needle, 1); ok {
                m = true
            }
        } else if fr, ok := strFindIn(v, text, t.Needle, 0); (ok && fr.col <= first) ||
            (t.s == "" && first == 0) {
            m = true
        }
        if t.negate {
            m = !m
        }
        if t.op == "" {
            r = m
        } else if t.op == "&" {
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
    if v.zoneR != 0 {
        zr = imin(v.zoneR, len(line))
    }
    if v.zoneL > zr {
        return ""
    }
    return sub(line, v.zoneL, zr+1)
}

// spanText is line l and up to spanN - 1 following in-scope lines joined.
func spanText(v *View, l, need int) string {
    // (built once, not joined again and again; and, when a match is at
    // most need long, only as far as one starting in line l can reach --
    // with SPAN ON BLANK *, every line searched took the rest of the file)
    first := zonePart(v, v.lt(l))
    var b strings.Builder
    b.WriteString(first)
    count := 1
    end := lastl(v)
    for k := nextInScope(v, l, 1); k <= end && (v.spanN == 0 || count < v.spanN); k = nextInScope(v, k, 1) {
        if need >= 0 && b.Len() >= len(first)+need {
            break
        }
        count++
        if v.spanBlank {
            b.WriteByte(' ')
        }
        b.WriteString(zonePart(v, v.lt(k)))
    }
    return b.String()
}

// spanNeed is the longest a match of string terms can be, or -1 if
// there is no telling (ARBCHAR, VARBLANK).
func spanNeed(v *View, terms []*STerm) int {
    need := 0
    for _, t := range terms {
        if t.rx != nil {
            continue
        }
        if v.varblank || v.arbOn && strings.Contains(t.s, v.arbChar) {
            return -1
        }
        need = imax(need, len(t.s))
    }
    return need
}

// strFind finds needle in line, honoring ZONE, CASE, ARBCHAR and
// VARBLANK, at or after column from (default 1: the start of the zone).
func strFind(v *View, line string, nd Needle, frm int) (FindRes, bool) {
    if frm == 0 {
        frm = 1
    }
    if nd.rx != nil && frm > v.zoneL {
        return reFindFrom(v, line, nd.rx, frm)
    }
    zl := imax(v.zoneL, frm)
    zr := len(line)
    if v.zoneR != 0 {
        zr = imin(v.zoneR, len(line))
    }
    // (nothing is found past the zone's end: an empty string, or $
    // alone, would be found at every column on past the line)
    if zl > zr+1 {
        return FindRes{}, false
    }
    seg := ""
    if zl <= zr {
        seg = sub(line, zl, zr+1)
    }
    r, ok := strFindIn(v, seg, nd, 0)
    if !ok {
        return r, false
    }
    r.col += zl - 1
    return r, true
}

// strFindIn is as strFind, but searching all of seg (no zone).
func strFindIn(v *View, seg string, nd Needle, frm int) (FindRes, bool) {
    if nd.rx != nil {
        return reFind(v, seg, nd.rx, frm)
    }
    needle := nd.s
    arb := ""
    if v.arbOn && !nd.exact && strings.Contains(needle, v.arbChar) {
        arb = v.arbChar
    }
    folded, fneedle := seg, needle
    if v.caseIgnore && !nd.exact {
        folded = upper(seg)
        // (all but the ARBCHAR, which may be a lower case letter)
        if arb != "" {
            parts := strings.Split(needle, arb)
            for i := range parts {
                parts[i] = upper(parts[i])
            }
            fneedle = strings.Join(parts, arb)
        } else {
            fneedle = upper(needle)
        }
    }
    vb := v.varblank && !nd.exact && strings.Contains(needle, " ")
    if arb == "" && !vb {
        p := find(fneedle, folded, 1)
        if p == 0 {
            return FindRes{}, false
        }
        return FindRes{p, len(needle), nil}, true
    }
    r, spans, ok := patFind(folded, fneedle, arb, vb)
    if !ok {
        return FindRes{}, false
    }
    if arb != "" {
        r.gaps = arbGaps(seg, spans)
    }
    return r, true
}

type patEl struct {
    kind string // "L", "A", "B"
    lit  string
}

// patFind is general string matching: literal pieces, arb (matching
// zero or more characters) and, with vb, blank runs.  The leftmost,
// shortest match.
func patFind(s, needle, arb string, vb bool) (FindRes, [][2]int, bool) {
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
func patBlanks(sc *Scanner, vb bool) (string, bool) {
    if !vb {
        return "", false
    }
    return sc.Many(csBlank)
}

// patCompile breaks needle into the pieces patFind matches: literal text
// (L), the arbitrary character arb's matches (A), and with vb (VARBLANK)
// runs of blanks (B).
func patCompile(needle, arb string, vb bool) []patEl {
    var el []patEl
    lit := ""
    sc := scan(needle)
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
        if r, ok := subnOK(s, i, len(e.lit)); ok && r == e.lit {
            return patMatch(s, el, k+1, i+len(e.lit), spans, failed, yield)
        }
    case "B":
        if j := many(csBlank, s, i); j > 0 {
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
        gaps = append(gaps, sub(s, sp[0], sp[1]))
    }
    return gaps
}

// reFindFrom is as strFind for regular expression rx, from column frm.
func reFindFrom(v *View, line string, rx *RxTerm, frm int) (FindRes, bool) {
    zl := v.zoneL
    zr := len(line)
    if v.zoneR != 0 {
        zr = imin(v.zoneR, len(line))
    }
    seg := ""
    if zl <= zr {
        seg = sub(line, zl, zr+1)
    }
    c := frm - zl + 1
    for {
        r, ok := reFind(v, seg, rx, c)
        if !ok {
            return r, false
        }
        if r.col >= c {
            r.col += zl - 1
            return r, true
        }
        c = r.col + 1
    }
}

// rxChar is the character internal byte b (128-255) is matched as: the
// one it stands for in the file's character set; one of the Unicode's
// private ones for a byte that stands for none (in BYTES, say), which
// matches only that byte.
func rxChar(c *Codec, b byte) string {
    if c != nil {
        switch c.kind {
        case "UTF8":
            if u, ok := c.dec[b]; ok {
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
    if rx.codec != v.codec {
        rx.codec, rx.pats = v.codec, [2][2]*regexp.Regexp{}
    }
    f := 0
    if v.caseIgnore {
        f = 1
    }
    if rx.pats[f][0] == nil {
        p, ok := rePat(v.codec, rx.src, f == 1)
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

// reFind finds regular expression rx in seg: the leftmost (longest)
// match at or after column frm (default 1).  The line is matched as the
// characters it holds (rxChar), a tab as one: its TAB_FILL bytes are left
// out, and the columns mapped back.  From a column after the first, what
// is before it still counts: ^ does not match there, and \b sees the
// character before.
func reFind(v *View, seg string, rx *RxTerm, frm int) (FindRes, bool) {
    from0, fromc := rxPats(v, rx)
    if from0 == nil {
        return FindRes{}, false
    }
    // the characters, with the byte each starts at and its column
    var u strings.Builder
    var at, cols []int
    tabs := v.fd.tabsin != 0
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
            u.WriteString(rxChar(v.codec, b))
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
