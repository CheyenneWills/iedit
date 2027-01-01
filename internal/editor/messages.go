// Messages (MSG, EMSG and their UTF-8 forms), the errors commands give
// for operands, QUERY's answers, and SET's lookup.

package editor

import (
    "strings"

    "iedit/internal/utils"
)

// QRes is a query result: QUERY shows title and the values; lines: one
// line each.  Values are UTF-8 (as EXTRACT gives them to a macro), not
// the file's own characters.
type QRes struct {
    Title string
    Vals  []string
    Multi bool
    Show  []string // what QUERY and STATUS show, if not vals (EXTRACT's)
    Lines []string // ... or the lines they show, whole (QUERY RING)
}

func Qr(title string, vals ...string) (*QRes, bool) {
    return &QRes{Title: title, Vals: vals}, true
}

func QrLines(title string, vals []string) (*QRes, bool) {
    if vals == nil {
        vals = []string{}
    }
    return &QRes{Title: title, Vals: vals, Multi: true}, true
}

func OnOff(x bool) string {
    if x {
        return "ON"
    }
    return "OFF"
}

var (
    SetOptions []CmdEntry
)
var (
    SetCurrentOption string
)

// SetLookup finds word (any case) in the SET options.
func SetLookup(word string) *CmdEntry {
    w := utils.Upper(word)
    for i := range SetOptions {
        c := &SetOptions[i]
        if len(w) >= c.Min && len(w) <= len(c.Name) && c.Name[:len(w)] == w {
            return c
        }
    }
    return nil
}

// WordList splits s into blank-delimited words.
func WordList(s string) []string {
    w := []string{}
    sc := utils.Scan(s)
    for {
        sc.Blanks()
        if sc.AtEnd() {
            break
        }
        w = append(w, sc.UptoOrEnd(utils.CsBlank))
    }
    return w
}

// Msg queues message s (in v.codec) for view v.
func Msg(v *View, s string) {
    v.Msgs = append(v.Msgs, s)
    v.Lastmsg = s
    v.LastmsgSet = true
}

// Emsg queues error message s (in v.codec) for view v, and fails.
func Emsg(v *View, s string) (string, bool) {
    Msg(v, s)
    return Failed()
}

// MsgUTF8 converts UTF-8 text s into v.codec and queues it for view v.
func MsgUTF8(v *View, s string) {
    Msg(v, FromUTF8Or(v, s))
}

// EmsgUTF8 converts UTF-8 text s into v.codec, queues it for view v, and fails.
func EmsgUTF8(v *View, s string) (string, bool) {
    return Emsg(v, FromUTF8Or(v, s))
}

// BadOperand fails with the message "Invalid operand: x".
// (No operand at all is "Missing operand(s)".)
func BadOperand(v *View, x string) (string, bool) {
    x = utils.TrimBoth(x)
    if x == "" {
        return MissingOperand(v)
    }
    return Emsg(v, "Invalid operand: "+x)
}

// MissingOperand fails with the message "Missing operand(s)".
func MissingOperand(v *View) (string, bool) {
    return Emsg(v, "Missing operand(s)")
}

// Onoff: ON or OFF; ok false if neither.
func Onoff(word string) (bool, bool) {
    switch utils.Upper(word) {
    case "ON":
        return true, true
    case "OFF":
        return false, true
    }
    return false, false
}

// SetOnoff sets an ON|OFF option through ptr from operand s; extra more
// words may follow.
func SetOnoff(v *View, s string, ptr *bool, extra int) (string, bool) {
    w := WordList(s)
    if len(w) >= 1 && len(w) <= 1+extra {
        if b, ok := Onoff(w[0]); ok {
            *ptr = b
            return Succeed()
        }
    }
    return BadOperand(v, s)
}

// NondispChar is SET NONDISP's character: the ring's.
var NondispChar = "\""

// ParseColor parses color operands from the front of w into c,
// stopping at the first word that is not one; returns what is left.
func ParseColor(w []string, c *Color, nonum bool) []string {
    for len(w) > 0 {
        a := utils.Upper(w[0])
        if n, ok := colorName(a, nonum); ok {
            c.Name = n
        } else if a == "ON" && len(w) > 1 {
            if n, ok := colorName(utils.Upper(w[1]), nonum); ok {
                w = w[1:]
                if n == "DEFAULT" {
                    c.Bg = ""
                } else {
                    c.Bg = n
                }
            } else {
                break
            }
        } else if utils.Abbrev(a, "REVVIDEO", 3) {
            c.Ext = "REVVIDEO"
        } else if utils.Abbrev(a, "BLINK", 3) {
            c.Ext = "BLINK"
        } else if utils.Abbrev(a, "UNDERLINE", 1) {
            c.Ext = "UNDERLINE"
        } else if utils.Abbrev(a, "NONE", 3) {
            c.Ext = "NONE"
        } else if utils.Abbrev(a, "HIGH", 1) || a == "BRIGHT" || a == "BOLD" {
            c.High = true
        } else if utils.Abbrev(a, "NOHIGH", 3) || a == "NOBRIGHT" || a == "NOBOLD" {
            c.High = false
        } else if len(a) == 3 && strings.HasPrefix(a, "PS") && strings.IndexByte("0123456789ABCDEF", a[2]) >= 0 {
            // (a program symbol set, PSn: no effect here)
        } else {
            break
        }
        w = w[1:]
    }
    return w
}

// colorName is the color word a (upper case) names.
func colorName(a string, nonum bool) (string, bool) {
    for _, n := range colorNames {
        k := 3
        switch n {
        case "BLUE", "RED", "PINK", "GREEN", "TURQUOISE", "YELLOW", "WHITE", "DEFAULT":
            k = 1
        }
        if len(a) >= k && len(a) <= len(n) && n[:len(a)] == a {
            return n, true
        }
    }
    if !nonum && a != "" && utils.AllIn(utils.CsDigits, a) {
        if n, ok := Number(a); ok && n <= 255 {
            return utils.Itoa(n), true
        }
    }
    if strings.HasPrefix(a, "RGB:") {
        h := a[4:]
        if len(h) == 6 && utils.AllIn(utils.CsDigits.Union(utils.Cs("ABCDEF")), h) {
            return a, true
        }
    }
    return "", false
}

// fKey: is option opt, with rest after it, a function key named as a PC
// keyboard has it -- F1 to F24, for PF1 to PF24 (F13 to F24 are
// Shift-F1 to Shift-F12)?
// fName is how IEDIT shows function key aid a: F5 for PF5 (XEDIT's
// name, which a macro's READ still gives); another key as it is.
func FName(a string) string {
    if d, ok := strings.CutPrefix(a, "PF"); ok && d != "" && utils.AllIn(utils.CsDigits, d) {
        return "F" + d
    }
    return a
}
