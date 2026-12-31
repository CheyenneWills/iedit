// Reading keys from the terminal.
//
// Keys are returned as names:
//
//	ENTER TAB S-TAB BS ESC UP DOWN LEFT RIGHT HOME END INS DEL PGUP PGDN
//	F1..F12  S-F1..S-F12  C-A..C-Z  C-TAB C-SPACE  A-x (Alt + character)
//	A-TAB A-ENTER  MOUSE  PASTE  RESIZE  LSP  UNKNOWN
//
// RESIZE is returned when the terminal window changes size; MOUSE for a
// mouse report; PASTE for a bracketed paste; LSP when the wait for a key
// is woken by news instead -- a language server, iedit --remote, a file
// changed on disk, SHELL output, the speller (events.go waits for them
// all together).
//
// Author: Cheyenne Wills (AI assisted by Claude)

package screen

import (
    "strings"
    "time"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

const (
    ESC_WAIT = 50   // ms to wait for the rest of an escape sequence
    IDLE_MS  = 1000 // ms without a key before kbd.idle is called
)

// kbdState is what the keyboard reader keeps: the terminal's escape
// sequences and the keys they are, keys to be read before the
// terminal's (a macro's, the rest of a paste), the text of the last
// paste, the last mouse event (button, column, row, press 1 or 0), the
// bytes of the last key it did not know (QUERY LASTKEY), and the
// editor's hooks: news to show while waiting for a key (a language
// server's: woken then says so), and nothing typed for a while.
type kbdState struct {
    seqs      map[string]string
    Typeahead []string
    paste     string
    Mouse     [4]int
    Unknown   string
    Poll      func() bool
    woken     bool
    idle      func()
}

var Kbd kbdState

// TtyBuf is what has been read from the terminal and not yet made keys.
var TtyBuf []byte

func keysInit() {
    KeysTable()
    TtyStart()
}

// KeysTable makes kbd.seqs: the terminal's sequences and their keys.
func KeysTable() {
    Kbd.Typeahead = nil
    Kbd.seqs = map[string]string{}
    set := func(name string, seqs ...string) {
        for _, s := range seqs {
            Kbd.seqs[s] = name
        }
    }
    // (with Shift, Alt or Ctrl, keyModSeq: S-UP, C-HOME ...)
    set("UP", "[A", "OA")
    set("DOWN", "[B", "OB")
    set("RIGHT", "[C", "OC")
    set("LEFT", "[D", "OD")
    set("HOME", "[H", "OH", "[1~", "[7~")
    set("END", "[F", "OF", "[4~", "[8~")
    Kbd.seqs["[2~"] = "INS"
    Kbd.seqs["[3~"] = "DEL"
    Kbd.seqs["[5~"] = "PGUP"
    Kbd.seqs["[6~"] = "PGDN"
    Kbd.seqs["[Z"] = "S-TAB"
    Kbd.seqs["[9;2u"] = "S-TAB"
    Kbd.seqs["[27;5;9~"] = "C-TAB"
    Kbd.seqs["[9;5u"] = "C-TAB"
    Kbd.seqs["OM"] = "ENTER"
    for i := 1; i <= 4; i++ {
        Kbd.seqs["O"+"PQRS"[i-1:i]] = "F" + utils.Itoa(i)
        Kbd.seqs["["+utils.Itoa(10+i)+"~"] = "F" + utils.Itoa(i)
        Kbd.seqs["[["+"ABCD"[i-1:i]] = "F" + utils.Itoa(i)
    }
    Kbd.seqs["[[E"] = "F5"
    fkeys := []int{15, 17, 18, 19, 20, 21, 23, 24}
    for i, n := range fkeys {
        Kbd.seqs["["+utils.Itoa(n)+"~"] = "F" + utils.Itoa(i+5)
    }
}

// keyModBase: the keys that may be named with modifiers (C-, A-, S-, in
// any mix) -- the cursor keys and the like, and F1..F12.
func keyModBase(k string) bool {
    switch k {
    case "UP", "DOWN", "LEFT", "RIGHT", "HOME", "END", "INS", "DEL", "PGUP", "PGDN":
        return true
    }
    if len(k) >= 2 && k[0] == 'F' {
        n, ok := editor.Number(k[1:])
        return ok && n >= 1 && n <= 12 && utils.Itoa(n) == k[1:]
    }
    return false
}

// KeyModSeq decodes a modified key as terminals send it (xterm's way):
// CSI 1;m X for the arrows, Home, End and F1..F4, CSI n;m ~ for the
// others, m-1 being Shift 1, Alt 2, Ctrl 4 (Meta 8, taken as Alt).
func KeyModSeq(seq string) (string, bool) {
    body := strings.TrimPrefix(seq, "[")
    if len(body) < 4 {
        return "", false
    }
    end := body[len(body)-1]
    n, m, ok := strings.Cut(body[:len(body)-1], ";")
    if !ok {
        return "", false
    }
    mods, ok1 := editor.Number(m)
    code, ok2 := editor.Number(n)
    if !ok1 || !ok2 || mods < 1 || mods > 16 {
        return "", false
    }
    base := ""
    if end == '~' {
        tilde := map[int]string{1: "HOME", 7: "HOME", 4: "END", 8: "END", 2: "INS", 3: "DEL",
            5:  "PGUP", 6: "PGDN", 11: "F1", 12: "F2", 13: "F3", 14: "F4", 15: "F5", 17: "F6",
            18: "F7", 19: "F8", 20: "F9", 21: "F10", 23: "F11", 24: "F12"}
        base = tilde[code]
    } else if code == 1 {
        letter := map[byte]string{'A': "UP", 'B': "DOWN", 'C': "RIGHT", 'D': "LEFT", 'H': "HOME",
            'F': "END", 'P': "F1", 'Q': "F2", 'R': "F3", 'S': "F4"}
        base = letter[end]
    }
    if base == "" {
        return "", false
    }
    b := mods - 1
    return formatKeyMods(b&4 != 0, b&(2|8) != 0, b&1 != 0) + base, true
}

// KeyPlain is key k without the modifiers it may have no use for here:
// C-UP is UP, C-S-HOME is HOME; on an F key Shift is kept (S-F5 is
// PF17), so C-S-F5 is S-F5.  Other keys are as they are.
func KeyPlain(k string) string {
    c, a, sh, base, dup := parseKeyMods(k)
    if dup || !keyModBase(base) || !(c || a || sh) {
        return k
    }
    if base[0] == 'F' && sh {
        return "S-" + base
    }
    return base
}

// readkeyPlain is the next key, as keyPlain makes it: for the lists and
// prompts, whose keys are fixed.
func readkeyPlain() string { return KeyPlain(Readkey()) }

// KeyNamed: is k a key's name, as the keys are named (SET KEY)?
func KeyNamed(k string) bool {
    if c, a, sh, base, dup := parseKeyMods(k); !dup && keyModBase(base) && (c || a || sh) {
        return true
    }
    switch k {
    case "ENTER", "TAB", "S-TAB", "BS", "ESC", "UP", "DOWN", "LEFT", "RIGHT",
        "HOME", "END", "INS", "DEL", "PGUP", "PGDN", "C-TAB", "A-TAB",
        "A-ENTER", "C-SPACE":
        return true
    }
    if _, ok := MouseKeyCanon(k, false); ok {
        return true
    }
    if len(k) == 3 && k[:2] == "A-" {
        return k[2] > ' ' && k[2] < 127
    }
    if len(k) == 3 && k[:2] == "C-" {
        return k[2] >= 'A' && k[2] <= 'Z' || strings.IndexByte("\\]^_", k[2]) >= 0
    }
    f := strings.TrimPrefix(k, "S-")
    if len(f) >= 2 && f[0] == 'F' {
        n, ok := editor.Number(f[1:])
        return ok && n >= 1 && n <= 12 && utils.Itoa(n) == f[1:] // (F01 is F1's other name)
    }
    return false
}

// parseKeyMods splits a key name's modifier prefixes (C- A- S-, in any
// order) from the key: whether each is there, the key, and dup if one is
// given twice.
func parseKeyMods(s string) (c, a, sh bool, rest string, dup bool) {
    rest = s
    for {
        switch {
        case strings.HasPrefix(rest, "C-"):
            if c {
                dup = true
            }
            c = true
            rest = rest[2:]
        case strings.HasPrefix(rest, "A-"):
            if a {
                dup = true
            }
            a = true
            rest = rest[2:]
        case strings.HasPrefix(rest, "S-"):
            if sh {
                dup = true
            }
            sh = true
            rest = rest[2:]
        default:
            return
        }
    }
}

func formatKeyMods(c, a, sh bool) string {
    m := ""
    if c {
        m += "C-"
    }
    if a {
        m += "A-"
    }
    if sh {
        m += "S-"
    }
    return m
}

// mouseBaseCanon is the canonical name of mouse key base (MOUSE1 ..
// MOUSE5, WHEELUP ...); aliases: names like LEFT or BUTTON1 taken too.
// False if it is not a mouse key.
func mouseBaseCanon(base string, aliases bool) (string, bool) {
    switch base {
    case "MOUSE1", "MOUSE2", "MOUSE3", "MOUSE4", "MOUSE5",
        "WHEELUP", "WHEELDOWN", "WHEELLEFT", "WHEELRIGHT":
        return base, true
    }
    if !aliases {
        return "", false
    }
    switch base {
    case "LEFT", "MB1", "BUTTON1":
        return "MOUSE1", true
    case "MIDDLE", "MB2", "BUTTON2":
        return "MOUSE2", true
    case "RIGHT", "MB3", "BUTTON3":
        return "MOUSE3", true
    case "BACK", "X1", "MB4", "BUTTON4", "MOUSE8":
        return "MOUSE4", true
    case "FORWARD", "X2", "MB5", "BUTTON5", "MOUSE9":
        return "MOUSE5", true
    case "SCROLLUP":
        return "WHEELUP", true
    case "SCROLLDOWN":
        return "WHEELDOWN", true
    case "SCROLLLEFT":
        return "WHEELLEFT", true
    case "SCROLLRIGHT":
        return "WHEELRIGHT", true
    }
    return "", false
}

// MouseKeyCanon canonicalizes a mouse button or wheel key name, ordering
// modifiers as C-, A-, S-.  If aliases is true, names such as LEFT,
// MIDDLE, RIGHT, and BUTTON1..BUTTON5 are also accepted.
func MouseKeyCanon(k string, aliases bool) (string, bool) {
    c, a, sh, base, dup := parseKeyMods(utils.Upper(k))
    if dup {
        return "", false
    }
    canon, ok := mouseBaseCanon(base, aliases)
    if !ok {
        return "", false
    }
    return formatKeyMods(c, a, sh) + canon, true
}

func IsMouseKey(k string) bool {
    _, ok := MouseKeyCanon(k, false)
    return ok
}

// CanonKeyName canonicalizes mouse key names (including in chords) and
// leaves keyboard key names unchanged.
func CanonKeyName(k string) string {
    l := strings.Split(k, ",")
    for i, part := range l {
        // (Shift-Tab is S-TAB, by any of its names)
        if part == "BTAB" || part == "SHIFT-TAB" {
            l[i] = "S-TAB"
        } else if m, ok := MouseKeyCanon(part, false); ok {
            l[i] = m
        } else if f, ok := fKeyCanon(part); ok {
            l[i] = f
        } else if c, a, sh, base, dup := parseKeyMods(part); !dup {
            // (PFn and F13..F24 with modifiers: C-PF5 is C-F5, C-PF13
            // C-S-F1)
            if f, ok := fKeyCanon(base); ok {
                base, sh = strings.TrimPrefix(f, "S-"), sh || strings.HasPrefix(f, "S-")
            }
            if keyModBase(base) {
                l[i] = formatKeyMods(c, a, sh) + base // (C-, A-, S-, in that order)
            }
        }
    }
    return strings.Join(l, ",")
}

// fKeyCanon: the function keys by their PF numbers -- PF1..PF24, and
// F13..F24 -- as the keys are named: F1..F12, S-F1..S-F12; a 0 before
// a digit as QUERY PF writes them (PF01, F05).
func fKeyCanon(k string) (string, bool) {
    d, pf := strings.CutPrefix(k, "PF")
    if !pf {
        d, _ = strings.CutPrefix(k, "F")
    }
    zero := len(d) == 2 && d[0] == '0'
    if zero {
        d = d[1:]
    }
    if d == k || d == "" || d[0] == '0' || len(d) > 2 || strings.Trim(d, "0123456789") != "" {
        return "", false
    }
    n := int(d[0] - '0')
    if len(d) == 2 {
        n = n*10 + int(d[1]-'0')
    }
    switch {
    case n > 24 || !pf && n <= 12 && !zero:
        return "", false
    case n > 12:
        return "S-F" + utils.Itoa(n-12), true
    }
    return "F" + utils.Itoa(n), true
}

// MouseKeyName decodes an SGR 1006 button code into its canonical key
// name and kind ("wheel", "left", "button", or "").
func MouseKeyName(b int) (string, string) {
    mod := formatKeyMods(b&16 != 0, b&8 != 0, b&4 != 0)
    switch {
    case b&64 != 0 && b&128 == 0:
        w := [...]string{"WHEELUP", "WHEELDOWN", "WHEELLEFT", "WHEELRIGHT"}
        return mod + w[b&3], "wheel"
    case b&128 != 0 && b&64 == 0:
        switch b & 3 {
        case 0:
            return mod + "MOUSE4", "button"
        case 1:
            return mod + "MOUSE5", "button"
        }
    case b&192 == 0:
        switch b & 3 {
        case 0:
            return mod + "MOUSE1", "left"
        case 1:
            return mod + "MOUSE2", "button"
        case 2:
            return mod + "MOUSE3", "button"
        }
    }
    return "", ""
}

// KeyName checks SET KEY's name k: a key's, or a chord's (keys with
// commas between them); "" if it is good, else what is wrong.
func KeyName(k string) string {
    l := strings.Split(k, ",")
    for _, x := range l {
        if !KeyNamed(x) {
            return "No key is called " + x + " (SHOWKEY shows keys' names)"
        }
        if len(l) > 1 && x == "ESC" {
            return "Esc cannot be in a chord (it cancels one)"
        }
    }
    return ""
}

// KeyChordStarts: does key k (or chord k, its first keys) start a chord
// that has been given something (in km)?
func KeyChordStarts(km *editor.KeyMap, k string) bool {
    for c := range km.Cmd {
        if strings.HasPrefix(c, k+",") {
            return true
        }
    }
    for c := range km.Fn {
        if strings.HasPrefix(c, k+",") {
            return true
        }
    }
    return false
}

func KeysMsnow() int64 { return time.Now().UnixNano() / 1e6 }

// Readkey is the next key: one typed ahead, else from the terminal.
func Readkey() string {
    if len(Kbd.Typeahead) > 0 {
        k := Kbd.Typeahead[0]
        Kbd.Typeahead = Kbd.Typeahead[1:]
        return k
    }
    return ReadkeyTty()
}

// keyReadPaste reads a bracketed paste (CSI 200~ has been read).
func keyReadPaste() string {
    var s strings.Builder
    for keysWait(1000) {
        s.WriteString(getch())
        t := s.String()
        if strings.HasSuffix(t, "\x1b[201~") {
            Kbd.paste = t[:len(t)-6]
            return "PASTE"
        }
    }
    Kbd.paste = s.String()
    return "PASTE"
}

// ReadkeyTty is the next key from the terminal.
func ReadkeyTty() string {
    if !keysWait(-1) {
        if Kbd.woken {
            Kbd.woken = false
            return "LSP"
        }
        return "RESIZE"
    }
    c := getch()
    switch c {
    case "\r", "\n":
        return "ENTER"
    case "\t":
        return "TAB"
    case "\x7f", "\b":
        return "BS"
    case "\x1b":
        return readkeyEsc()
    case "\x00":
        return "C-SPACE"
    }
    if c[0] < 32 {
        return "C-" + string([]byte{c[0] + 64})
    }
    return utf8Rest(c)
}

// readkeyEsc is the key an Esc starts: Esc alone, a sequence a key sends
// (ESC [ ..., ESC O x), or Alt with a key.
func readkeyEsc() string {
    if !keysWait(ESC_WAIT) {
        return "ESC"
    }
    c := getch()
    switch c {
    case "[":
        if !keysWait(ESC_WAIT) {
            return "A-[" // (ESC [ alone)
        }
        return readkeyCSI()
    case "O":
        // (ESC O alone is Alt-Shift-O)
        if !keysWait(ESC_WAIT) {
            return "A-O"
        }
        c = getch()
        if k, ok := Kbd.seqs["O"+c]; ok {
            return k
        }
        Kbd.Unknown = "\x1bO" + c
        return "UNKNOWN"
    case "\x1b":
        return "ESC"
    case "\t":
        return "A-TAB"
    case "\r", "\n":
        return "A-ENTER"
    }
    if c[0] >= 0x80 {
        // (Alt with a character not ASCII: no key's name -- its other
        // bytes read, not typed)
        Kbd.Unknown = "\x1b" + utf8Rest(c)
        return "UNKNOWN"
    }
    return "A-" + utils.Upper(c)
}

// readkeyCSI is the key (or paste, or mouse event) a control sequence
// sends, its ESC [ read.
func readkeyCSI() string {
    seq := csiRead()
    switch {
    case seq == "[200~":
        return keyReadPaste()
    case strings.HasPrefix(seq, "[<"):
        return csiMouse(seq)
    }
    if k, ok := Kbd.seqs[seq]; ok {
        return k
    }
    if k, ok := KeyModSeq(seq); ok {
        return k
    }
    Kbd.Unknown = "\x1b" + seq
    return "UNKNOWN"
}

// csiRead is a control sequence from its [ to its final byte (@ to ~),
// as far as it comes in time; [[x (the Linux console's F1..F5) whole.
func csiRead() string {
    seq := "["
    for keysWait(ESC_WAIT) {
        c := getch()
        seq += c
        if c[0] >= 64 && c[0] < 127 {
            if seq == "[[" && keysWait(ESC_WAIT) {
                seq += getch()
            }
            break
        }
    }
    return seq
}

// csiMouse is the mouse event in SGR report seq ([<b;x;yM pressed, m
// released), in kbd.mouse; UNKNOWN if it was cut short.
func csiMouse(seq string) string {
    sc := utils.Scan(seq)
    sc.Match("[<")
    num := func() int {
        d, _ := sc.Many(utils.CsDigits)
        n, _ := utils.Integer(d)
        return n
    }
    b := num()
    sc.Match(";")
    x := num()
    sc.Match(";")
    y := num()
    p := 0
    if sc.Match("M") {
        p = 1
    } else if !sc.Match("m") || x < 1 || y < 1 {
        // (cut short: no event at row 0, column 0)
        Kbd.Unknown = "\x1b" + seq
        return "UNKNOWN"
    }
    Kbd.Mouse = [4]int{b, x, y, p}
    return "MOUSE"
}

// utf8Rest is character c, the lead byte read, with the rest of its bytes
// as they come (those that do).
func utf8Rest(c string) string {
    if c[0] >= 0xC2 && c[0] <= 0xF4 {
        n := 1
        if c[0] >= 0xF0 {
            n = 3
        } else if c[0] >= 0xE0 {
            n = 2
        }
        for i := 0; i < n; i++ {
            if !keysWait(ESC_WAIT) {
                break
            }
            c += getch()
        }
    }
    return c
}
