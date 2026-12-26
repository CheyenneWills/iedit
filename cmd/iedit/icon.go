// Helpers for the Icon idioms the editor is written in: strings indexed
// from 1 with Icon's positions, character sets, and string scanning.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "math"
    "strconv"
    "strings"
)

// Cset is a set of bytes (an Icon cset).
type Cset [4]uint64

// cs makes the cset of the bytes in s.
func cs(s string) Cset {
    var c Cset
    for i := 0; i < len(s); i++ {
        c[s[i]>>6] |= 1 << (s[i] & 63)
    }
    return c
}

// csRange makes the cset of bytes lo..hi.
func csRange(lo, hi int) Cset {
    var c Cset
    for b := lo; b <= hi; b++ {
        c[b>>6] |= 1 << (uint(b) & 63)
    }
    return c
}

func (c Cset) Has(b byte) bool { return c[b>>6]&(1<<(b&63)) != 0 }

func (c Cset) Union(d Cset) Cset {
    return Cset{c[0] | d[0], c[1] | d[1], c[2] | d[2], c[3] | d[3]}
}

func (c Cset) Minus(d Cset) Cset {
    return Cset{c[0] &^ d[0], c[1] &^ d[1], c[2] &^ d[2], c[3] &^ d[3]}
}

// Not is the complement (~c).
func (c Cset) Not() Cset { return Cset{^c[0], ^c[1], ^c[2], ^c[3]} }

// Size is the number of bytes in c (*c).
func (c Cset) Size() int {
    n := 0
    for b := 0; b < 256; b++ {
        if c.Has(byte(b)) {
            n++
        }
    }
    return n
}

// Str is the bytes of c in order (string(c)).
func (c Cset) Str() string {
    var b strings.Builder
    for i := 0; i < 256; i++ {
        if c.Has(byte(i)) {
            b.WriteByte(byte(i))
        }
    }
    return b.String()
}

var (
    csUcase   = csRange('A', 'Z')
    csLcase   = csRange('a', 'z')
    csLetters = csUcase.Union(csLcase)
    csDigits  = csRange('0', '9')
    csHigh    = csRange(128, 255)
    csAll     = csRange(0, 255)
    csBlank   = cs(" ")
    csWord    = csLetters.Union(csDigits).Union(cs("_"))
    csHex     = csDigits.Union(cs("abcdefABCDEF"))
)

// pos converts Icon position i (1..n+1, or 0 and negatives from the end)
// in a string of length n to a 0-based offset; ok is false if out of
// range.
func ipos(i, n int) (int, bool) {
    if i <= 0 {
        i = n + 1 + i
    }
    if i < 1 || i > n+1 {
        return 0, false
    }
    return i - 1, true
}

// sub is s[i:j] in Icon; ok false if a position is out of range.
func subOK(s string, i, j int) (string, bool) {
    a, ok1 := ipos(i, len(s))
    b, ok2 := ipos(j, len(s))
    if !ok1 || !ok2 {
        return "", false
    }
    if a > b {
        a, b = b, a
    }
    return s[a:b], true
}

// sub is s[i:j] in Icon, "" if out of range.
func sub(s string, i, j int) string {
    r, _ := subOK(s, i, j)
    return r
}

// from is s[i:0].
func from(s string, i int) string { return sub(s, i, 0) }

// subn is s[i+:n] in Icon.
func subn(s string, i, n int) string {
    a, ok := ipos(i, len(s))
    if !ok || n < 0 {
        return ""
    }
    return sub(s, a+1, a+1+n)
}

// subnOK is s[i+:n], failing if out of range.
func subnOK(s string, i, n int) (string, bool) {
    a, ok := ipos(i, len(s))
    if !ok || n < 0 {
        return "", false
    }
    return subOK(s, a+1, a+1+n)
}

// at is s[i] (1-based, negatives from the end), "" if out of range.
func at(s string, i int) string {
    a, ok := ipos(i, len(s))
    if !ok || a >= len(s) {
        return ""
    }
    return s[a : a+1]
}

// ch is the byte s[i] (1-based), 0 if out of range.
func ch(s string, i int) byte {
    if i < 1 || i > len(s) {
        return 0
    }
    return s[i-1]
}

// setAt is s with s[i] (1-based) replaced by r.
func setAt(s string, i int, r string) string {
    if i < 1 || i > len(s) {
        return s
    }
    return s[:i-1] + r + s[i:]
}

// trim drops trailing blanks.
func trim(s string) string { return strings.TrimRight(s, " ") }

// trimBoth drops leading and trailing blanks (trim(s, ' ', 0)).
func trimBoth(s string) string { return strings.Trim(s, " ") }

// trimLeft drops leading blanks (trim(s, ' ', 1)).
func trimLeft(s string) string { return strings.TrimLeft(s, " ") }

// trimC drops trailing bytes in c.
func trimC(s string, c Cset) string {
    i := len(s)
    for i > 0 && c.Has(s[i-1]) {
        i--
    }
    return s[:i]
}

// trimCBoth drops leading and trailing bytes in c.
func trimCBoth(s string, c Cset) string {
    s = trimC(s, c)
    i := 0
    for i < len(s) && c.Has(s[i]) {
        i++
    }
    return s[i:]
}

func repl(s string, n int) string {
    if n <= 0 {
        return ""
    }
    return strings.Repeat(s, n)
}

// left is s in n columns, padded with blanks on the right or cut.
func left(s string, n int) string { return leftP(s, n, " ") }

func leftP(s string, n int, pad string) string {
    if n < 0 {
        n = 0
    }
    if len(s) >= n {
        return s[:n]
    }
    p := repl(pad, (n-len(s))/len(pad)+1)
    return s + p[:n-len(s)]
}

// right is s in n columns, padded on the left or cut from the left.
func right(s string, n int) string { return rightP(s, n, " ") }

func rightP(s string, n int, pad string) string {
    if n < 0 {
        n = 0
    }
    if len(s) >= n {
        return s[len(s)-n:]
    }
    p := repl(pad, (n-len(s))/len(pad)+1)
    return p[len(p)-(n-len(s)):] + s
}

// imap is Icon's map(s, from, to).
func imap(s, f, t string) string {
    var m [256]byte
    for i := range m {
        m[i] = byte(i)
    }
    for i := 0; i < len(f) && i < len(t); i++ {
        m[f[i]] = t[i]
    }
    b := []byte(s)
    for i, c := range b {
        b[i] = m[c]
    }
    return string(b)
}

func upper(s string) string {
    b := []byte(s)
    for i, c := range b {
        if c >= 'a' && c <= 'z' {
            b[i] = c - 32
        }
    }
    return string(b)
}

func lower(s string) string {
    b := []byte(s)
    for i, c := range b {
        if c >= 'A' && c <= 'Z' {
            b[i] = c + 32
        }
    }
    return string(b)
}

// find is find(s1, s2, i): the 1-based position of s1 in s2 from i, or 0.
func find(s1, s2 string, i int) int {
    a, ok := ipos(i, len(s2))
    if !ok {
        return 0
    }
    k := strings.Index(s2[a:], s1)
    if k < 0 {
        return 0
    }
    return a + k + 1
}

// upto is upto(c, s, i): the first position from i of a byte in c, or 0.
func upto(c Cset, s string, i int) int {
    a, ok := ipos(i, len(s))
    if !ok {
        return 0
    }
    for k := a; k < len(s); k++ {
        if c.Has(s[k]) {
            return k + 1
        }
    }
    return 0
}

// many is many(c, s, i): the position after a run of bytes in c at i, or 0.
func many(c Cset, s string, i int) int {
    a, ok := ipos(i, len(s))
    if !ok || a >= len(s) || !c.Has(s[a]) {
        return 0
    }
    k := a
    for k < len(s) && c.Has(s[k]) {
        k++
    }
    return k + 1
}

// match is match(s1, s2, i): the position after s1 if s2 has it at i, or 0.
func match(s1, s2 string, i int) int {
    a, ok := ipos(i, len(s2))
    if !ok || !strings.HasPrefix(s2[a:], s1) {
        return 0
    }
    return a + 1 + len(s1)
}

func hasAny(c Cset, s string) bool { return upto(c, s, 1) > 0 }

func allIn(c Cset, s string) bool {
    for i := 0; i < len(s); i++ {
        if !c.Has(s[i]) {
            return false
        }
    }
    return true
}

func imin(a int, b ...int) int {
    for _, x := range b {
        if x < a {
            a = x
        }
    }
    return a
}

func imax(a int, b ...int) int {
    for _, x := range b {
        if x > a {
            a = x
        }
    }
    return a
}

func itoa(n int) string { return strconv.Itoa(n) }

// integer is Icon's integer(s): blanks around it allowed, a sign, and
// radix literals (16rFF); ok false if s is not one.
// isDecimalReal: is t a real number in decimal, with no sign: digits with
// a point in them or before them, and an exponent if any (1.5, .5, 2e3).
func isDecimalReal(t string) bool {
    i, digits := 0, 0
    for i < len(t) && t[i] >= '0' && t[i] <= '9' {
        i, digits = i+1, digits+1
    }
    if i < len(t) && t[i] == '.' {
        i++
        for i < len(t) && t[i] >= '0' && t[i] <= '9' {
            i, digits = i+1, digits+1
        }
    }
    if digits == 0 {
        return false
    }
    if i < len(t) && (t[i] == 'e' || t[i] == 'E') {
        i++
        if i < len(t) && (t[i] == '+' || t[i] == '-') {
            i++
        }
        e := i
        for i < len(t) && t[i] >= '0' && t[i] <= '9' {
            i++
        }
        if i == e {
            return false
        }
    }
    return i == len(t)
}

// integer is the integer s stands for, as Icon reads one: an optional
// sign, decimal digits or a radix (16rFF), a real truncated; false if s
// is not a number.
func integer(s string) (int, bool) {
    s = strings.Trim(s, " \t")
    if s == "" {
        return 0, false
    }
    neg := false
    t := s
    if t[0] == '+' || t[0] == '-' {
        neg = t[0] == '-'
        t = t[1:]
    }
    if t == "" {
        return 0, false
    }
    var n int64
    var err error
    if k := strings.IndexAny(t, "rR"); k > 0 {
        base, e := strconv.Atoi(t[:k])
        if e != nil || base < 2 || base > 36 || k+1 >= len(t) {
            return 0, false
        }
        var u uint64
        u, err = strconv.ParseUint(t[k+1:], base, 63)
        n = int64(u)
    } else {
        if !allIn(csDigits, t) {
            // a real number truncated, as integer("1.5") is 1 (written as
            // Icon writes one: not NaN, Inf, -5 again, 1_0 or hex)
            if !isDecimalReal(t) {
                return 0, false
            }
            f, e := strconv.ParseFloat(t, 64)
            if e != nil {
                return 0, false
            }
            if neg {
                f = -f
            }
            if f > 9e18 || f < -9e18 {
                return 0, false
            }
            return int(max(math.MinInt, min(math.MaxInt, f))), true
        }
        n, err = strconv.ParseInt(t, 10, 64)
        if err != nil {
            // too big for 64 bits: as large as can be
            n = 1 << 62
            err = nil
        }
    }
    if err != nil {
        return 0, false
    }
    if neg {
        n = -n
    }
    // (as large as an int can be, where an int is 32 bits)
    n = max(math.MinInt, min(math.MaxInt, n))
    return int(n), true
}

// Scanner is Icon string scanning: &subject and &pos.
type Scanner struct {
    S   string
    Pos int // 1-based
}

func scan(s string) *Scanner { return &Scanner{S: s, Pos: 1} }

// Rest is &subject[&pos:0].
func (sc *Scanner) Rest() string { return sc.S[sc.Pos-1:] }

// AtEnd is pos(0).
func (sc *Scanner) AtEnd() bool { return sc.Pos > len(sc.S) }

// Tab moves to position i, returning what it passed over.
func (sc *Scanner) Tab(i int) string {
    r := sub(sc.S, sc.Pos, i)
    p, _ := ipos(i, len(sc.S))
    sc.Pos = p + 1
    return r
}

// TabEnd is tab(0).
func (sc *Scanner) TabEnd() string { return sc.Tab(len(sc.S) + 1) }

// Move is move(n); ok false if there are fewer than n left.
func (sc *Scanner) Move(n int) (string, bool) {
    np := sc.Pos + n
    if np < 1 || np > len(sc.S)+1 {
        return "", false
    }
    return sc.Tab(np), true
}

// Many is tab(many(c)); ok false if none.
func (sc *Scanner) Many(c Cset) (string, bool) {
    p := many(c, sc.S, sc.Pos)
    if p == 0 {
        return "", false
    }
    return sc.Tab(p), true
}

// Blanks is tab(many(' ')) with failure ignored.
func (sc *Scanner) Blanks() string {
    r, _ := sc.Many(csBlank)
    return r
}

// Upto is tab(upto(c)); ok false if no byte of c follows.
func (sc *Scanner) Upto(c Cset) (string, bool) {
    p := upto(c, sc.S, sc.Pos)
    if p == 0 {
        return "", false
    }
    return sc.Tab(p), true
}

// UptoOrEnd is tab(upto(c) | 0).
func (sc *Scanner) UptoOrEnd(c Cset) string {
    if r, ok := sc.Upto(c); ok {
        return r
    }
    return sc.TabEnd()
}

// Find is tab(find(s)); ok false if s does not follow.
func (sc *Scanner) Find(s string) (string, bool) {
    p := find(s, sc.S, sc.Pos)
    if p == 0 {
        return "", false
    }
    return sc.Tab(p), true
}

// FindOrEnd is tab(find(s) | 0).
func (sc *Scanner) FindOrEnd(s string) string {
    if r, ok := sc.Find(s); ok {
        return r
    }
    return sc.TabEnd()
}

// Match is =s: ok true (and moved past it) if s is next.
func (sc *Scanner) Match(s string) bool {
    p := match(s, sc.S, sc.Pos)
    if p == 0 {
        return false
    }
    sc.Pos = p
    return true
}

// Peek is the next byte, or 0 at the end.
func (sc *Scanner) Peek() byte {
    if sc.AtEnd() {
        return 0
    }
    return sc.S[sc.Pos-1]
}

// Any is tab(any(c)).
func (sc *Scanner) Any(c Cset) (string, bool) {
    if sc.AtEnd() || !c.Has(sc.S[sc.Pos-1]) {
        return "", false
    }
    return sc.Tab(sc.Pos + 1), true
}

// abbrev: is word (any case) an abbreviation of full at least min long?
func abbrev(word, full string, min int) bool {
    w := upper(word)
    return len(w) >= min && len(w) <= len(full) && strings.HasPrefix(full, w)
}

// words is the blank-separated words of s.
func words(s string) []string { return strings.Fields(s) }
