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

package editor

import "iedit/internal/utils"

type Codec struct {
    Kind  string          // "UTF8", "LATIN1" or "BYTES"
    Dec   map[byte]string // UTF8: internal byte -> UTF-8 string
    Enc   map[string]byte // UTF8: UTF-8 string -> internal byte
    Nextb int             // UTF8: the next internal byte to give out
    Ff    bool            // byte FF is a character (TABSIN OFF), not a tab's filler
    Id    int             // which codec it is, for the screen (codecID)
}

var codecs int // codecs made: each one's id

func NewCodec(kind string) *Codec {
    codecs++
    return &Codec{Kind: kind, Dec: map[byte]string{}, Enc: map[string]byte{}, Nextb: 128, Id: codecs}
}

// CodecFor chooses the codec for a file whose lines (raw bytes) are raws.
func CodecFor(raws []string) *Codec {
    high := false
    for _, l := range raws {
        if utils.HasAny(utils.CsHigh, l) {
            high = true
            break
        }
    }
    if !high {
        return NewCodec("UTF8")
    }
    for _, l := range raws {
        if !Utf8Valid(l) {
            return NewCodec("LATIN1")
        }
    }
    c := NewCodec("UTF8")
    for _, l := range raws {
        if _, ok := DecodeLine(c, l); !ok {
            return NewCodec("BYTES")
        }
    }
    return c
}

// Utf8Valid: is s valid UTF-8 (as the editor takes it)?
func Utf8Valid(s string) bool {
    i := 0
    for i < len(s) {
        if s[i] < 128 {
            i++
            continue
        }
        n := Utf8CharLen(s, i)
        if n == 0 {
            return false
        }
        i += n
    }
    return true
}

// Utf8CharLen is the length of the multi-byte UTF-8 character at s[i]
// (0-based), or 0 if there is not one.
func Utf8CharLen(s string, i int) int {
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

// DecodeLine is a raw line as the editor holds it; ok false if raw is
// not valid UTF-8 or a UTF8 codec has no internal bytes left.
func DecodeLine(c *Codec, raw string) (string, bool) {
    if c.Kind != "UTF8" || !utils.HasAny(utils.CsHigh, raw) {
        return raw, true
    }
    saved := c.Nextb
    var added []string
    rollback := func() {
        for _, u := range added {
            b := c.Enc[u]
            delete(c.Enc, u)
            delete(c.Dec, b)
        }
        c.Nextb = saved
    }
    out := make([]byte, 0, len(raw))
    i := 0
    for i < len(raw) {
        if raw[i] < 128 {
            out = append(out, raw[i])
            i++
            continue
        }
        if n := Utf8CharLen(raw, i); n > 0 {
            u := raw[i : i+n]
            was := c.Nextb
            b, ok := Utf8Internal(c, u)
            if !ok {
                rollback()
                return "", false
            }
            if c.Nextb > was {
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

// DecodeExisting turns UTF-8 string s into v's internal bytes without
// allocating new slots in a UTF8 codec (unmapped non-ASCII runes become ?).
func DecodeExisting(v *View, s string) string {
    if v.Codec == nil || v.Codec.Kind != "UTF8" {
        return FromUTF8Or(v, s)
    }
    if !utils.HasAny(utils.CsHigh, s) {
        return s
    }
    return utf8Bytes(v.Codec, s, func(c *Codec, u string) (byte, bool) {
        b, ok := c.Enc[u]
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
        n := Utf8CharLen(s, i)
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

// DecodeOr is decodeLine(c, s) | s.
func DecodeOr(c *Codec, s string) string {
    if r, ok := DecodeLine(c, s); ok {
        return r
    }
    return decodeLossy(c, s)
}

// decodeLossy is raw UTF-8 text as the editor holds it, a character that
// has no place in the file's 127 (or is not UTF-8) as "?": never the raw
// bytes, which would stand for other characters.
func decodeLossy(c *Codec, raw string) string {
    if c == nil || c.Kind != "UTF8" || !utils.HasAny(utils.CsHigh, raw) {
        return raw
    }
    return utf8Bytes(c, raw, Utf8Internal)
}

// Utf8Internal is the internal byte for UTF-8 character u, giving it one
// if need be.
func Utf8Internal(c *Codec, u string) (byte, bool) {
    if b, ok := c.Enc[u]; ok {
        return b, true
    }
    if c.Nextb > 254 {
        return 0, false
    }
    b := byte(c.Nextb)
    c.Nextb++
    c.Enc[u] = b
    c.Dec[b] = u
    return b, true
}

// EncodeLine is a line as the editor holds it, back to raw bytes.
func EncodeLine(c *Codec, s string) string {
    if c.Kind != "UTF8" || utils.Upto(utils.CsRange(128, 254), s, 1) == 0 {
        return s
    }
    out := make([]byte, 0, len(s))
    for i := 0; i < len(s); i++ {
        b := s[i]
        if b < 128 {
            out = append(out, b)
            continue
        }
        if u, ok := c.Dec[b]; ok {
            out = append(out, u...)
        } else {
            out = append(out, b)
        }
    }
    return string(out)
}

// CodecGlyph is what to send to the terminal for internal byte b
// (128-254); ok false if it cannot be shown.
func CodecGlyph(c *Codec, b byte) (string, bool) {
    switch c.Kind {
    case "UTF8":
        // (a C1 control, U+0080 to U+009F, is not sent: the terminal
        // would act on it -- U+009B is CSI)
        u, ok := c.Dec[b]
        if ok && len(u) == 2 && u[0] == 0xC2 && u[1] <= 0x9F {
            return "", false
        }
        return u, ok
    case "LATIN1":
        if b < 160 {
            return "", false // C1 controls
        }
        return utils.Utf8Encode(int(b)), true
    }
    return "", false
}

// CodecInput is the internal byte for a character typed as UTF-8 string
// u, or fails.
func CodecInput(c *Codec, u string) (string, bool) {
    switch c.Kind {
    case "UTF8":
        b, ok := Utf8Internal(c, u)
        return string([]byte{b}), ok
    case "LATIN1":
        n, ok := Utf8Codepoint(u)
        if ok && n >= 160 && n <= 255 && !(n == 255 && !c.Ff) {
            return string([]byte{byte(n)}), true
        }
    }
    return "", false
}

// ToUTF8 is a line as the editor holds it (tabs as tabs), in UTF-8.
func ToUTF8(v *View, s string) string {
    if v == nil || v.Codec == nil {
        return s
    }
    if v.Fd != nil && v.Fd.Tabsin != 0 {
        s = TabCompress(s)
    }
    switch v.Codec.Kind {
    case "UTF8":
        return EncodeLine(v.Codec, s)
    case "LATIN1":
        return Latin1ToUTF8(s)
    }
    return s
}

// fromUTF8 is UTF-8 text as the editor holds it in view v (Latin-1 files
// get ? for characters Latin-1 does not have); ok false if a UTF8 codec
// has no bytes left.
// fromUTF8Or is UTF-8 text s as view v's file holds it, a character with
// no place left in it as "?" (decodeLossy), never the raw bytes.
func FromUTF8Or(v *View, s string) string {
    if v == nil || v.Codec == nil {
        return s
    }
    if t, ok := FromUTF8(v, s); ok {
        return t
    }
    return decodeLossy(v.Codec, s)
}

// FromUTF8 is UTF-8 text s in view v's character set (the editor's own
// bytes for the file's characters); false if s has a character the file
// cannot hold.
func FromUTF8(v *View, s string) (string, bool) {
    if v == nil || v.Codec == nil {
        return s, true
    }
    switch v.Codec.Kind {
    case "UTF8":
        return DecodeLine(v.Codec, s)
    case "LATIN1":
        out := make([]byte, 0, len(s))
        i := 0
        for i < len(s) {
            if s[i] < 128 {
                out = append(out, s[i])
                i++
                continue
            }
            if n := Utf8CharLen(s, i); n > 0 {
                cp, _ := Utf8Codepoint(s[i : i+n])
                if cp <= 255 && !(cp == 255 && !v.Codec.Ff) {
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
    if !v.Codec.Ff && utils.HasAny(utils.CsHigh, s) {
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

func Latin1ToUTF8(s string) string {
    if !utils.HasAny(utils.CsHigh, s) {
        return s
    }
    out := make([]byte, 0, len(s)+8)
    for i := 0; i < len(s); i++ {
        if s[i] < 128 {
            out = append(out, s[i])
        } else {
            out = append(out, utils.Utf8Encode(int(s[i]))...)
        }
    }
    return string(out)
}

// Utf8Codepoint is the code point of a UTF-8 character.
func Utf8Codepoint(u string) (int, bool) {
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
    if c == 0xFF && v.Fd.Tabsin != 0 {
        return "  "
    }
    n := int(c)
    if n > 127 && v.Codec.Kind == "UTF8" {
        u, ok := v.Codec.Dec[c]
        if !ok {
            return "**"
        }
        n, _ = Utf8Codepoint(u)
        if n > 255 {
            return "**"
        }
    }
    return string([]byte{digits[n/16], digits[n%16]})
}

func HexText(v *View, s string) string {
    r := make([]byte, 0, 2*len(s))
    for i := 0; i < len(s); i++ {
        r = append(r, hexOf(v, s[i])...)
    }
    return string(r)
}

// HexChar is the character (internal form) whose code is n (0 to 255) in
// view v's file -- in a UTF-8 file, U+0000 to U+00FF -- or fails if a
// UTF-8 file has no internal byte left for it.
func HexChar(v *View, n int) (string, bool) {
    if v.Codec.Kind != "UTF8" && n == 255 && !v.Codec.Ff {
        return "", false
    }
    if n < 128 || v.Codec.Kind != "UTF8" {
        return string([]byte{byte(n)}), true
    }
    b, ok := Utf8Internal(v.Codec, utils.Utf8Encode(n))
    return string([]byte{b}), ok
}
