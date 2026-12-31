// Character sets: UTF-8 (and Latin-1) inside a one byte, one column
// editor.
//
// Inside the editor every character is one byte and one column, which is
// what the column-based commands (ZONE, VERIFY, CHANGE, TRUNC ...) and
// the 3270-style screen expect.  Each file gets a codec:
//
//	UTF8    the file is valid UTF-8.  Each different non-ASCII character
//	        is given an internal byte, 128 to 254, as it is met (in the
//	        file, or typed); the screen draws those bytes as the real
//	        characters and saving turns them back into UTF-8.  So up to
//	        127 different non-ASCII characters per file.
//	LATIN1  the file is not valid UTF-8: its bytes are taken as Latin-1
//	        and kept as they are.
//	BYTES   a UTF-8 file with more than 127 different non-ASCII
//	        characters: its bytes are kept as they are and non-ASCII
//	        ones shown as the NONDISP character.
//
// Byte 255 is never a character in UTF8 files: it is the filler that
// follows a tab (see the tab functions in edit.go).
//
// Author: Cheyenne Wills (AI assisted by Claude)

package utils

import (
    "math"
    "strconv"
    "strings"
)

// Utf8Encode is the UTF-8 for code point n.
func Utf8Encode(n int) string {
    switch {
    case n < 0x80:
        return string([]byte{byte(n)})
    case n < 0x800:
        return string([]byte{byte(0xC0 + n/64), byte(0x80 + n%64)})
    case n < 0x10000:
        return string([]byte{byte(0xE0 + n/4096), byte(0x80 + (n/64)%64), byte(0x80 + n%64)})
    }
    return string([]byte{byte(0xF0 + n/262144), byte(0x80 + (n/4096)%64),
        byte(0x80 + (n/64)%64), byte(0x80 + n%64)})
}

// SplitLines splits text into lines as Icon's read() does.
func SplitLines(s string) []string {
    if s == "" {
        return []string{}
    }
    s = strings.TrimSuffix(s, "\n")
    l := strings.Split(s, "\n")
    for i, x := range l {
        l[i] = strings.TrimSuffix(x, "\r")
    }
    return l
}

// Cset is a set of bytes (an Icon cset).
type Cset [4]uint64

// Cs makes the cset of the bytes in s.
func Cs(s string) Cset {
    var c Cset
    for i := 0; i < len(s); i++ {
        c[s[i]>>6] |= 1 << (s[i] & 63)
    }
    return c
}

// CsRange makes the cset of bytes lo..hi.
func CsRange(lo, hi int) Cset {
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
    CsUcase   = CsRange('A', 'Z')
    CsLcase   = CsRange('a', 'z')
    CsLetters = CsUcase.Union(CsLcase)
    CsDigits  = CsRange('0', '9')
    CsHigh    = CsRange(128, 255)
    CsAll     = CsRange(0, 255)
    CsBlank   = Cs(" ")
    CsWord    = CsLetters.Union(CsDigits).Union(Cs("_"))
    CsHex     = CsDigits.Union(Cs("abcdefABCDEF"))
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
func SubOK(s string, i, j int) (string, bool) {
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

// Sub is s[i:j] in Icon, "" if out of range.
func Sub(s string, i, j int) string {
    r, _ := SubOK(s, i, j)
    return r
}

// From is s[i:0].
func From(s string, i int) string { return Sub(s, i, 0) }

// Subn is s[i+:n] in Icon.
func Subn(s string, i, n int) string {
    a, ok := ipos(i, len(s))
    if !ok || n < 0 {
        return ""
    }
    return Sub(s, a+1, a+1+n)
}

// SubnOK is s[i+:n], failing if out of range.
func SubnOK(s string, i, n int) (string, bool) {
    a, ok := ipos(i, len(s))
    if !ok || n < 0 {
        return "", false
    }
    return SubOK(s, a+1, a+1+n)
}

// at is s[i] (1-based, negatives from the end), "" if out of range.
func at(s string, i int) string {
    a, ok := ipos(i, len(s))
    if !ok || a >= len(s) {
        return ""
    }
    return s[a : a+1]
}

// Ch is the byte s[i] (1-based), 0 if out of range.
func Ch(s string, i int) byte {
    if i < 1 || i > len(s) {
        return 0
    }
    return s[i-1]
}

// SetAt is s with s[i] (1-based) replaced by r.
func SetAt(s string, i int, r string) string {
    if i < 1 || i > len(s) {
        return s
    }
    return s[:i-1] + r + s[i:]
}

// Trim drops trailing blanks.
func Trim(s string) string { return strings.TrimRight(s, " ") }

// TrimBoth drops leading and trailing blanks (trim(s, ' ', 0)).
func TrimBoth(s string) string { return strings.Trim(s, " ") }

// TrimLeft drops leading blanks (trim(s, ' ', 1)).
func TrimLeft(s string) string { return strings.TrimLeft(s, " ") }

// TrimC drops trailing bytes in c.
func TrimC(s string, c Cset) string {
    i := len(s)
    for i > 0 && c.Has(s[i-1]) {
        i--
    }
    return s[:i]
}

// TrimCBoth drops leading and trailing bytes in c.
func TrimCBoth(s string, c Cset) string {
    s = TrimC(s, c)
    i := 0
    for i < len(s) && c.Has(s[i]) {
        i++
    }
    return s[i:]
}

func Repl(s string, n int) string {
    if n <= 0 {
        return ""
    }
    return strings.Repeat(s, n)
}

// Left is s in n columns, padded with blanks on the right or cut.
func Left(s string, n int) string { return leftP(s, n, " ") }

// leftP is left with pad (repeated) in place of blanks.
func leftP(s string, n int, pad string) string {
    if n < 0 {
        n = 0
    }
    if len(s) >= n {
        return s[:n]
    }
    p := Repl(pad, (n-len(s))/len(pad)+1)
    return s + p[:n-len(s)]
}

// Right is s in n columns, padded on the left or cut from the left.
func Right(s string, n int) string { return RightP(s, n, " ") }

// RightP is right with pad (repeated) in place of blanks.
func RightP(s string, n int, pad string) string {
    if n < 0 {
        n = 0
    }
    if len(s) >= n {
        return s[len(s)-n:]
    }
    p := Repl(pad, (n-len(s))/len(pad)+1)
    return p[len(p)-(n-len(s)):] + s
}

// Imap is Icon's map(s, from, to).
func Imap(s, f, t string) string {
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

func Upper(s string) string {
    b := []byte(s)
    for i, c := range b {
        if c >= 'a' && c <= 'z' {
            b[i] = c - 32
        }
    }
    return string(b)
}

func Lower(s string) string {
    b := []byte(s)
    for i, c := range b {
        if c >= 'A' && c <= 'Z' {
            b[i] = c + 32
        }
    }
    return string(b)
}

// Find is find(s1, s2, i): the 1-based position of s1 in s2 from i, or 0.
func Find(s1, s2 string, i int) int {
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

// Upto is upto(c, s, i): the first position from i of a byte in c, or 0.
func Upto(c Cset, s string, i int) int {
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

// Many is many(c, s, i): the position after a run of bytes in c at i, or 0.
func Many(c Cset, s string, i int) int {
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

func HasAny(c Cset, s string) bool { return Upto(c, s, 1) > 0 }

// AllIn: is every byte of s in c?  (Yes for an empty s.)
func AllIn(c Cset, s string) bool {
    for i := 0; i < len(s); i++ {
        if !c.Has(s[i]) {
            return false
        }
    }
    return true
}

func Imin(a int, b ...int) int {
    for _, x := range b {
        if x < a {
            a = x
        }
    }
    return a
}

func Imax(a int, b ...int) int {
    for _, x := range b {
        if x > a {
            a = x
        }
    }
    return a
}

func Itoa(n int) string { return strconv.Itoa(n) }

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

// Integer is the integer s stands for, as Icon reads one: an optional
// sign, decimal digits or a radix (16rFF), a real truncated; false if s
// is not a number.
func Integer(s string) (int, bool) {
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
        if !AllIn(CsDigits, t) {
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

func Scan(s string) *Scanner { return &Scanner{S: s, Pos: 1} }

// Rest is &subject[&pos:0].
func (sc *Scanner) Rest() string { return sc.S[sc.Pos-1:] }

// AtEnd is pos(0).
func (sc *Scanner) AtEnd() bool { return sc.Pos > len(sc.S) }

// Tab moves to position i, returning what it passed over.
func (sc *Scanner) Tab(i int) string {
    r := Sub(sc.S, sc.Pos, i)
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
    p := Many(c, sc.S, sc.Pos)
    if p == 0 {
        return "", false
    }
    return sc.Tab(p), true
}

// Blanks is tab(many(' ')) with failure ignored.
func (sc *Scanner) Blanks() string {
    r, _ := sc.Many(CsBlank)
    return r
}

// Upto is tab(upto(c)); ok false if no byte of c follows.
func (sc *Scanner) Upto(c Cset) (string, bool) {
    p := Upto(c, sc.S, sc.Pos)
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
    p := Find(s, sc.S, sc.Pos)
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

// Abbrev: is word (any case) an abbreviation of full at least min long?
func Abbrev(word, full string, min int) bool {
    w := Upper(word)
    return len(w) >= min && len(w) <= len(full) && strings.HasPrefix(full, w)
}

// words is the blank-separated words of s.
func words(s string) []string { return strings.Fields(s) }
