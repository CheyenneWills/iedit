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

package main

type Codec struct {
    kind  string          // "UTF8", "LATIN1" or "BYTES"
    dec   map[byte]string // UTF8: internal byte -> UTF-8 string
    enc   map[string]byte // UTF8: UTF-8 string -> internal byte
    nextb int             // UTF8: the next internal byte to give out
    ff    bool            // byte FF is a character (TABSIN OFF), not a tab's filler
}

func newCodec(kind string) *Codec {
    return &Codec{kind: kind, dec: map[byte]string{}, enc: map[string]byte{}, nextb: 128}
}

// codecFor chooses the codec for a file whose lines (raw bytes) are raws.
func codecFor(raws []string) *Codec {
    high := false
    for _, l := range raws {
        if hasAny(csHigh, l) {
            high = true
            break
        }
    }
    if !high {
        return newCodec("UTF8")
    }
    for _, l := range raws {
        if !utf8Valid(l) {
            return newCodec("LATIN1")
        }
    }
    c := newCodec("UTF8")
    for _, l := range raws {
        if _, ok := decodeLine(c, l); !ok {
            return newCodec("BYTES")
        }
    }
    return c
}

// utf8Valid: is s valid UTF-8 (as the editor takes it)?
func utf8Valid(s string) bool {
    i := 0
    for i < len(s) {
        if s[i] < 128 {
            i++
            continue
        }
        n := utf8CharLen(s, i)
        if n == 0 {
            return false
        }
        i += n
    }
    return true
}

// utf8CharLen is the length of the multi-byte UTF-8 character at s[i]
// (0-based), or 0 if there is not one.
func utf8CharLen(s string, i int) int {
    if i >= len(s) {
        return 0
    }
    b := s[i]
    var n int
    switch {
    case b >= 0xC2 && b <= 0xDF:
        n = 1
    case b >= 0xE0 && b <= 0xEF:
        n = 2
    case b >= 0xF0 && b <= 0xF4:
        n = 3
    default:
        return 0
    }
    // (the second byte's range as RFC 3629 has it: no overlong forms, no
    // UTF-16 surrogates, nothing past U+10FFFF)
    lo, hi := byte(0x80), byte(0xBF)
    switch b {
    case 0xE0:
        lo = 0xA0
    case 0xED:
        hi = 0x9F
    case 0xF0:
        lo = 0x90
    case 0xF4:
        hi = 0x8F
    }
    for k := 1; k <= n; k++ {
        if i+k >= len(s) || s[i+k] < 0x80 || s[i+k] > 0xBF {
            return 0
        }
        if k == 1 && (s[i+1] < lo || s[i+1] > hi) {
            return 0
        }
    }
    return n + 1
}

// decodeLine is a raw line as the editor holds it; ok false if raw is
// not valid UTF-8 or a UTF8 codec has no internal bytes left.
func decodeLine(c *Codec, raw string) (string, bool) {
    if c.kind != "UTF8" || !hasAny(csHigh, raw) {
        return raw, true
    }
    saved := c.nextb
    var added []string
    rollback := func() {
        for _, u := range added {
            b := c.enc[u]
            delete(c.enc, u)
            delete(c.dec, b)
        }
        c.nextb = saved
    }
    out := make([]byte, 0, len(raw))
    i := 0
    for i < len(raw) {
        if raw[i] < 128 {
            out = append(out, raw[i])
            i++
            continue
        }
        if n := utf8CharLen(raw, i); n > 0 {
            u := raw[i : i+n]
            was := c.nextb
            b, ok := utf8Internal(c, u)
            if !ok {
                rollback()
                return "", false
            }
            if c.nextb > was {
                added = append(added, u)
            }
            out = append(out, b)
            i += n
        } else {
            rollback()
            return "", false
        }
    }
    return string(out), true
}

// decodeExisting turns UTF-8 string s into v's internal bytes without
// allocating new slots in a UTF8 codec (unmapped non-ASCII runes become ?).
func decodeExisting(v *View, s string) string {
    if v.codec == nil || v.codec.kind != "UTF8" {
        return fromUTF8Or(v, s)
    }
    if !hasAny(csHigh, s) {
        return s
    }
    return utf8Bytes(v.codec, s, func(c *Codec, u string) (byte, bool) {
        b, ok := c.enc[u]
        return b, ok
    })
}

// utf8Bytes is UTF-8 text s in UTF8 codec c's internal bytes: ASCII as
// it is, each other character the byte byteFor gives it, "?" where it
// gives none (or the text is not UTF-8 there).
func utf8Bytes(c *Codec, s string, byteFor func(*Codec, string) (byte, bool)) string {
    out := make([]byte, 0, len(s))
    for i := 0; i < len(s); {
        if s[i] < 128 {
            out = append(out, s[i])
            i++
            continue
        }
        n := utf8CharLen(s, i)
        if n == 0 {
            out = append(out, '?')
            i++
            continue
        }
        if b, ok := byteFor(c, s[i:i+n]); ok {
            out = append(out, b)
        } else {
            out = append(out, '?')
        }
        i += n
    }
    return string(out)
}

// decodeOr is decodeLine(c, s) | s.
func decodeOr(c *Codec, s string) string {
    if r, ok := decodeLine(c, s); ok {
        return r
    }
    return decodeLossy(c, s)
}

// decodeLossy is raw UTF-8 text as the editor holds it, a character that
// has no place in the file's 127 (or is not UTF-8) as "?": never the raw
// bytes, which would stand for other characters.
func decodeLossy(c *Codec, raw string) string {
    if c == nil || c.kind != "UTF8" || !hasAny(csHigh, raw) {
        return raw
    }
    return utf8Bytes(c, raw, utf8Internal)
}

// utf8Internal is the internal byte for UTF-8 character u, giving it one
// if need be.
func utf8Internal(c *Codec, u string) (byte, bool) {
    if b, ok := c.enc[u]; ok {
        return b, true
    }
    if c.nextb > 254 {
        return 0, false
    }
    b := byte(c.nextb)
    c.nextb++
    c.enc[u] = b
    c.dec[b] = u
    return b, true
}

// encodeLine is a line as the editor holds it, back to raw bytes.
func encodeLine(c *Codec, s string) string {
    if c.kind != "UTF8" || upto(csRange(128, 254), s, 1) == 0 {
        return s
    }
    out := make([]byte, 0, len(s))
    for i := 0; i < len(s); i++ {
        b := s[i]
        if b < 128 {
            out = append(out, b)
            continue
        }
        if u, ok := c.dec[b]; ok {
            out = append(out, u...)
        } else {
            out = append(out, b)
        }
    }
    return string(out)
}

// codecGlyph is what to send to the terminal for internal byte b
// (128-254); ok false if it cannot be shown.
func codecGlyph(c *Codec, b byte) (string, bool) {
    switch c.kind {
    case "UTF8":
        // (a C1 control, U+0080 to U+009F, is not sent: the terminal
        // would act on it -- U+009B is CSI)
        u, ok := c.dec[b]
        if ok && len(u) == 2 && u[0] == 0xC2 && u[1] <= 0x9F {
            return "", false
        }
        return u, ok
    case "LATIN1":
        if b < 160 {
            return "", false // C1 controls
        }
        return utf8Encode(int(b)), true
    }
    return "", false
}

// codecInput is the internal byte for a character typed as UTF-8 string
// u, or fails.
func codecInput(c *Codec, u string) (string, bool) {
    switch c.kind {
    case "UTF8":
        b, ok := utf8Internal(c, u)
        return string([]byte{b}), ok
    case "LATIN1":
        n, ok := utf8Codepoint(u)
        if ok && n >= 160 && n <= 255 && !(n == 255 && !c.ff) {
            return string([]byte{byte(n)}), true
        }
    }
    return "", false
}

// toUTF8 is a line as the editor holds it (tabs as tabs), in UTF-8.
func toUTF8(v *View, s string) string {
    if v == nil || v.codec == nil {
        return s
    }
    if v.fd != nil && v.fd.tabsin != 0 {
        s = tabCompress(s)
    }
    switch v.codec.kind {
    case "UTF8":
        return encodeLine(v.codec, s)
    case "LATIN1":
        return latin1ToUTF8(s)
    }
    return s
}

// fromUTF8 is UTF-8 text as the editor holds it in view v (Latin-1 files
// get ? for characters Latin-1 does not have); ok false if a UTF8 codec
// has no bytes left.
// fromUTF8Or is UTF-8 text s as view v's file holds it, a character with
// no place left in it as "?" (decodeLossy), never the raw bytes.
func fromUTF8Or(v *View, s string) string {
    if v == nil || v.codec == nil {
        return s
    }
    if t, ok := fromUTF8(v, s); ok {
        return t
    }
    return decodeLossy(v.codec, s)
}

// fromUTF8 is UTF-8 text s in view v's character set (the editor's own
// bytes for the file's characters); false if s has a character the file
// cannot hold.
func fromUTF8(v *View, s string) (string, bool) {
    if v == nil || v.codec == nil {
        return s, true
    }
    switch v.codec.kind {
    case "UTF8":
        return decodeLine(v.codec, s)
    case "LATIN1":
        out := make([]byte, 0, len(s))
        i := 0
        for i < len(s) {
            if s[i] < 128 {
                out = append(out, s[i])
                i++
                continue
            }
            if n := utf8CharLen(s, i); n > 0 {
                cp, _ := utf8Codepoint(s[i : i+n])
                if cp <= 255 && !(cp == 255 && !v.codec.ff) {
                    out = append(out, byte(cp))
                } else {
                    out = append(out, '?')
                }
                i += n
            } else {
                out = append(out, '?')
                i++
            }
        }
        return string(out), true
    }
    if !v.codec.ff && hasAny(csHigh, s) {
        out := []byte(s)
        for i, b := range out {
            if b == TAB_FILL_B {
                out[i] = '?'
            }
        }
        return string(out), true
    }
    return s, true
}

func latin1ToUTF8(s string) string {
    if !hasAny(csHigh, s) {
        return s
    }
    out := make([]byte, 0, len(s)+8)
    for i := 0; i < len(s); i++ {
        if s[i] < 128 {
            out = append(out, s[i])
        } else {
            out = append(out, utf8Encode(int(s[i]))...)
        }
    }
    return string(out)
}

// utf8Encode is the UTF-8 for code point n.
func utf8Encode(n int) string {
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

// utf8Codepoint is the code point of a UTF-8 character.
func utf8Codepoint(u string) (int, bool) {
    if u == "" {
        return 0, false
    }
    b := int(u[0])
    if b < 0x80 {
        return b, true
    }
    var n int
    switch {
    case b < 0xE0:
        n = b % 32
    case b < 0xF0:
        n = b % 16
    default:
        n = b % 8
    }
    for k := 1; k < len(u); k++ {
        n = n*64 + int(u[k])%64
    }
    return n, true
}

// Hexadecimal (VERIFY Hex)

// hexOf is the two hexadecimal digits shown for character c (internal
// form) of view v's file: its code -- in a UTF-8 file its code point, or
// ** if that is over FF -- or blanks for the filler after a tab (TABSIN).
func hexOf(v *View, c byte) string {
    const digits = "0123456789ABCDEF"
    if c == 0xFF && v.fd.tabsin != 0 {
        return "  "
    }
    n := int(c)
    if n > 127 && v.codec.kind == "UTF8" {
        u, ok := v.codec.dec[c]
        if !ok {
            return "**"
        }
        n, _ = utf8Codepoint(u)
        if n > 255 {
            return "**"
        }
    }
    return string([]byte{digits[n/16], digits[n%16]})
}

func hexText(v *View, s string) string {
    r := make([]byte, 0, 2*len(s))
    for i := 0; i < len(s); i++ {
        r = append(r, hexOf(v, s[i])...)
    }
    return string(r)
}

// hexChar is the character (internal form) whose code is n (0 to 255) in
// view v's file -- in a UTF-8 file, U+0000 to U+00FF -- or fails if a
// UTF-8 file has no internal byte left for it.
func hexChar(v *View, n int) (string, bool) {
    if v.codec.kind != "UTF8" && n == 255 && !v.codec.ff {
        return "", false
    }
    if n < 128 || v.codec.kind != "UTF8" {
        return string([]byte{byte(n)}), true
    }
    b, ok := utf8Internal(v.codec, utf8Encode(n))
    return string([]byte{b}), ok
}
