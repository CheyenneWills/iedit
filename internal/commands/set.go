// SET options.
//
// Each option is [name, minimum abbreviation, function].  The function is
// called with the view and the operand string; it puts a message and
// fails on an error.  Most options may be given without the
// word SET.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package commands

import (
    "sort"
    "strings"
    "unicode/utf8"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// SetCommand: SET option operands -- the option looked up (its
// abbreviation) and set; an unknown option is said.
func SetCommand(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    opt, _ := sc.Many(utils.CsLetters)
    rest := sc.TabEnd()
    if opt == "" {
        return editor.Emsg(v, "Missing SET option")
    }
    // (SET F5 is SET PF5: the keys as a PC keyboard names them)
    if fKey(opt, rest) {
        opt = "PF"
    }
    if c := editor.SetLookup(opt); c != nil {
        editor.SetCurrentOption = c.Name
        return c.Fn(v, rest)
    }
    return editor.Emsg(v, "Invalid SET option: "+opt)
}

// SetOnoffDo sets an ON|OFF option that takes more than a flag: set is
// called with the setting once operand s is found to be ON or OFF.
func SetOnoffDo(v *editor.View, s string, set func(on bool)) (string, bool) {
    a := utils.TrimBoth(s)
    if a == "" {
        return editor.MissingOperand(v)
    }
    on, ok := editor.Onoff(a)
    if !ok {
        return editor.BadOperand(v, a)
    }
    set(on)
    return editor.Succeed()
}

// SetMask: MASK Immed [text] | MASK Define | MASK Modify.
func SetMask(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    w, ok := sc.Many(utils.CsLetters)
    if !ok {
        return editor.MissingOperand(v)
    }
    w = utils.Upper(w)
    if utils.Abbrev(w, "IMMED", 1) {
        sc.Match(" ")
        v.Mask = sc.TabEnd()
        return editor.Succeed()
    }
    sc.Blanks()
    if !sc.AtEnd() {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    if utils.Abbrev(w, "DEFINE", 1) {
        c := editor.Scr.Cols
        if c == 0 {
            c = 80
        }
        v.Cmdtext = screen.ScaleText(v, c-6, 1)
    } else if utils.Abbrev(w, "MODIFY", 1) {
        v.Cmdtext = v.Mask
    } else {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    v.Maskdef = true
    return editor.Succeed()
}

func SetTofeof(v *editor.View, s string) (string, bool) { return editor.SetOnoff(v, s, &v.Tofeof, 0) }

func SetColptr(v *editor.View, s string) (string, bool) { return editor.SetOnoff(v, s, &v.ColptrOn, 0) }

// SetHex: SET HEX ON|OFF -- at once for the targets of the commands
// after it (SUPERSET's FILLER X'20', say).
func SetHex(v *editor.View, s string) (string, bool) {
    r, ok := editor.SetOnoff(v, s, &v.Hex, 0)
    editor.TgtFor(v)
    return r, ok
}

// SetTabline: TABLine ON|OFF [M[+n|-n]|[+|-]n].
func SetTabline(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return editor.BadOperand(v, s)
    }
    state, ok := editor.Onoff(w[0])
    if !ok {
        return editor.BadOperand(v, s)
    }
    if len(w) == 2 {
        if _, ok := screen.SpecRow(w[1], 24); !ok {
            return editor.BadOperand(v, w[1])
        }
        v.TablinePos = utils.Upper(w[1])
    }
    if state {
        v.Tabline = v.TablinePos
    } else {
        v.Tabline = ""
    }
    return editor.Succeed()
}

func SetEnter(v *editor.View, s string) (string, bool) { return setAidkey(v, s, "ENTER", 0) }

// SetAlt: ALT n [p].
func SetAlt(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return editor.BadOperand(v, s)
    }
    n, ok := utils.Integer(w[0])
    if !ok || n < 0 {
        return editor.BadOperand(v, w[0])
    }
    if len(w) == 2 {
        p, ok := utils.Integer(w[1])
        if !ok || p < 0 {
            return editor.BadOperand(v, w[1])
        }
        v.Fd.Alt = p
    }
    v.Fd.AltAuto = v.Fd.Alt - n
    return editor.Succeed()
}

// SetAutosave: AUtosave n|OFF.
func SetAutosave(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) != 1 {
        return editor.BadOperand(v, s)
    }
    if utils.Upper(w[0]) == "OFF" {
        v.Autosave = 0
    } else {
        n, ok := utils.Integer(w[0])
        if !ok || n <= 0 {
            return editor.BadOperand(v, w[0])
        }
        v.Autosave = n
    }
    return editor.Succeed()
}

func SetWrap(v *editor.View, s string) (string, bool) { return editor.SetOnoff(v, s, &v.Wrap, 0) }

func SetPf(v *editor.View, s string) (string, bool) { return setAidkey(v, s, "PF", 24) }

func SetPa(v *editor.View, s string) (string, bool) { return setAidkey(v, s, "PA", 3) }

// setAidkey: SET PFn or PAn (kind PF or PA, keys 1 to most).
func setAidkey(v *editor.View, s, kind string, most int) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    n := ""
    ni := 0
    if most != 0 {
        d, _ := sc.Many(utils.CsDigits)
        k, ok := editor.Number(d)
        if !ok {
            return editor.Emsg(v, "Invalid "+kind+" key: "+kind+s)
        }
        ni = k
        n = utils.Itoa(k)
    }
    sc.Blanks()
    p := sc.Pos
    w, _ := sc.Many(utils.CsLetters)
    w = utils.Upper(w)
    mode := ""
    if (w == "BEFORE" || w == "AFTER" || w == "ONLY" || w == "IGNORE") && (sc.AtEnd() || sc.Peek() == ' ') {
        mode = w
        sc.Blanks()
    } else {
        sc.Pos = p
    }
    // (blanks at the end of the text are the command's: SET PF5 CINSERT
    // X...)
    str := sc.TabEnd()
    if utils.Trim(str) == "" {
        str = ""
    }
    if most > 0 && !(1 <= ni && ni <= most) {
        return editor.Emsg(v, "Invalid "+kind+" key: "+kind+n)
    }
    if str == "" && kind == "ENTER" && mode == "IGNORE" {
        // (XEDIT's behavior: Enter in the file area does nothing, not
        // even move the cursor; elsewhere it is Enter)
        editor.KeysOf(v)["ENTER"] = &editor.PfDef{Mode: "IGNORE", Str: ""}
    } else if str == "" {
        delete(editor.KeysOf(v), kind+n)
    } else {
        u := utils.Upper(str)
        if u == "TABKEY" || u == "NULLKEY" || u == "COPYKEY" {
            str = u
        }
        if mode == "" {
            if str[0] == '?' || str[0] == '=' {
                mode = "ONLY"
            } else {
                mode = "BEFORE"
            }
        }
        editor.KeysOf(v)[kind+n] = &editor.PfDef{Mode: mode, Str: str}
    }
    // (the key that is this PF key -- S-F1 for PF13 -- loses what SET
    // KEY or KEYDEF gave it)
    if kind == "PF" {
        km := screen.KeymapOf(v)
        for k, a := range km.Aid {
            if a == kind+n {
                delete(km.Fn, k)
                km.ForgetCmd(k)
            }
        }
    }
    return editor.Succeed()
}

// SetDisplay: DISPlay n [m|*].
func SetDisplay(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return editor.BadOperand(v, s)
    }
    lo, ok := editor.Number(w[0])
    if !ok || lo < 0 {
        return editor.BadOperand(v, w[0])
    }
    hi := lo
    if len(w) >= 2 {
        if w[1] == "*" {
            hi = -1
        } else {
            h, ok := editor.Number(w[1])
            if !ok || h < lo {
                return editor.BadOperand(v, w[1])
            }
            hi = h
        }
    }
    v.DispLo = lo
    v.DispHi = hi
    return editor.Succeed()
}

// SetScale: SCALe ON|OFF [M[+n|-n]|[+|-]n].
func SetScale(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return editor.BadOperand(v, s)
    }
    state, ok := editor.Onoff(w[0])
    if !ok {
        return editor.BadOperand(v, s)
    }
    if len(w) >= 2 {
        if _, ok := screen.SpecRow(w[1], 24); !ok {
            return editor.BadOperand(v, w[1])
        }
        v.ScalePos = utils.Upper(w[1])
    }
    if state {
        v.Scale = v.ScalePos
    } else {
        v.Scale = ""
    }
    return editor.Succeed()
}

// SetScope: SCOPE Display|All.
func SetScope(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 1 {
        a := utils.Upper(w[0])
        if utils.Abbrev(a, "DISPLAY", 1) {
            v.ScopeAll = false
            return editor.Succeed()
        }
        if utils.Abbrev(a, "ALL", 1) {
            v.ScopeAll = true
            return editor.Succeed()
        }
    }
    return editor.BadOperand(v, s)
}

// wordEnds: does a word end where rest starts -- at its end, or a blank?
func wordEnds(rest string) bool { return rest == "" || rest[0] == ' ' || rest[0] == '\t' }

// setKey: KEY name [function] | KEY name COMMAND [mode] text.
// setKeydef: KEYDEF name [BEFORE|AFTER|ONLY|IGNORE] c commands -- key
// name runs the commands, separated by character c whatever LINEND is;
// KEYDEF name alone: the default again.
func SetKeydef(v *editor.View, s string) (string, bool) {
    ctx, s := screen.KeyContextSplit(s)
    sc := utils.Scan(s)
    sc.Blanks()
    k := screen.CanonKeyName(utils.Upper(sc.UptoOrEnd(utils.CsBlank)))
    if k == "" {
        return editor.MissingOperand(v)
    }
    sc.Blanks()
    if sc.AtEnd() {
        return SetKey(v, strings.TrimSpace(ctx+" "+k))
    }
    if e := screen.KeyName(k); e != "" {
        return editor.Emsg(v, e)
    }
    mode := keyModeWord(sc)
    c, _ := sc.Move(1)
    if !sc.AtEnd() && !sc.Match(" ") {
        return editor.BadOperand(v, s)
    }
    cmd := utils.TrimBoth(sc.TabEnd())
    if cmd == "" {
        return editor.MissingOperand(v)
    }
    km := screen.KeymapOf(v)
    k = keyGiven(v, ctx, k)
    delete(km.Fn, k)
    km.ForgetCmd(k)
    km.Cmd[k] = cmd
    km.Sep[k] = c
    if mode != "" {
        km.Mode[k] = mode
    }
    return editor.Succeed()
}

// keyModeWord is the word BEFORE, AFTER, ONLY or IGNORE at sc, if it is
// there, and the blanks after it (as SET Fn takes it), else "".
func keyModeWord(sc *utils.Scanner) string {
    p := sc.Pos
    w, _ := sc.Many(utils.CsLetters)
    w = utils.Upper(w)
    if (w == "BEFORE" || w == "AFTER" || w == "ONLY" || w == "IGNORE") && (sc.AtEnd() || sc.Peek() == ' ') {
        sc.Blanks()
        return w
    }
    sc.Pos = p
    return ""
}

// keySpecial is command text cmd, TABKEY, NULLKEY or COPYKEY in
// capitals (what a key does without an attention, as for SET Fn).
func keySpecial(cmd string) string {
    switch u := utils.Upper(utils.TrimBoth(cmd)); u {
    case "TABKEY", "NULLKEY", "COPYKEY":
        return u
    }
    return cmd
}

// keyGiven: key k is being given something for context ctx ("" for
// everywhere); the name it is kept under (CMDLINE:A-UP).  For
// everywhere, the PF key it is loses its own setting, and the contexts'
// initial settings for it go (SET KEY ENTER: Enter is ENTER in the text
// too, as on XEDIT); settings given for a context stay.
func keyGiven(v *editor.View, ctx, k string) string {
    if ctx != "" {
        return ctx + ":" + k
    }
    keyForgetAid(v, k)
    keyDropDefaults(v, k)
    return k
}

// keyDropDefaults takes away the contexts' settings for key k that are
// still the initial ones.
func keyDropDefaults(v *editor.View, k string) {
    km, base := screen.KeymapOf(v), screen.KeymapOf(nil)
    for _, c := range screen.KeyContexts {
        q := c.Name + ":" + k
        if f, ok := km.Fn[q]; ok && base.Fn[q] == f {
            delete(km.Fn, q)
        }
        if x, ok := km.Cmd[q]; ok && base.Cmd[q] == x && km.Sep[q] == base.Sep[q] && km.Mode[q] == base.Mode[q] {
            km.ForgetCmd(q)
        }
    }
}

// keyAid is the PF key that key k is (F5: PF5, S-F1: PF13), "" for
// another.  (Not the PA keys: given a command by SET KEY, Alt-1 is no
// longer PA1, the key that stops a macro.)
func keyAid(v *editor.View, k string) string {
    if a := screen.KeymapOf(v).Aid[k]; strings.HasPrefix(a, "PF") {
        return a
    }
    return ""
}

// keyForgetAid: key k is given a function or commands by SET KEY or
// KEYDEF, so the PF key it is has no setting of its own.
func keyForgetAid(v *editor.View, k string) {
    if a := keyAid(v, k); a != "" {
        delete(editor.KeysOf(v), a)
    }
}

// SetKey: SET KEY [context] name [function | COMMAND text | ...] -- what a
// key does (everywhere, or in one part of the screen); name alone puts it
// back.  The file's setting, as its PF keys are.
func SetKey(v *editor.View, s string) (string, bool) {
    km := screen.KeymapOf(v) // (the file's, as its PF keys are)
    ctx, s := screen.KeyContextSplit(s)
    {
        sc := utils.Scan(s)
        sc.Blanks()
        k := screen.CanonKeyName(utils.Upper(sc.UptoOrEnd(utils.CsBlank)))
        sc.Blanks()
        f, _ := sc.Many(utils.CsLetters)
        // (COMMAND a word of its own: COMMAND/x is no function's name)
        if utils.Upper(f) == "COMMAND" && wordEnds(sc.Rest()) {
            sc.Blanks()
            mode := keyModeWord(sc)
            cmd := sc.TabEnd()
            if utils.Trim(cmd) == "" {
                return editor.MissingOperand(v)
            }
            if e := screen.KeyName(k); e != "" {
                return editor.Emsg(v, e)
            }
            k = keyGiven(v, ctx, k)
            delete(km.Fn, k)
            km.ForgetCmd(k)
            km.Cmd[k] = keySpecial(cmd)
            if mode != "" {
                km.Mode[k] = mode
            }
            return editor.Succeed()
        }
    }
    w := editor.WordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return editor.BadOperand(v, s)
    }
    k := screen.CanonKeyName(utils.Upper(w[0]))
    if e := screen.KeyName(k); e != "" {
        return editor.Emsg(v, e)
    }
    if len(w) < 2 {
        // (for a context: its setting there goes, the key doing there
        // what it does everywhere)
        if ctx != "" {
            q := ctx + ":" + k
            delete(km.Fn, q)
            km.ForgetCmd(q)
            return editor.Succeed()
        }
        // (no function or command: the key's own -- Enter is Enter, UP
        // moves the cursor up)
        delete(km.Fn, k)
        km.ForgetCmd(k)
        keyDropDefaults(v, k)
        // (a PF key: its initial setting again)
        if a := keyAid(v, k); a != "" {
            if d := editor.DefaultPfkeys()[a]; d != nil {
                editor.KeysOf(v)[a] = &editor.PfDef{Mode: d.Mode, Str: d.Str}
            } else {
                delete(editor.KeysOf(v), a)
            }
        }
        return editor.Succeed()
    }
    f := utils.Upper(w[1])
    switch f {
    case "AREANEXT", "AREAPREV", "FIELDNEXT", "FIELDPREV", "TABCHAR", "RETURN", "UNDO",
        "CURSORUP", "CURSORDOWN", "CURSORLEFT", "CURSORRIGHT", "HOME", "END",
        "INSERTTOGGLE", "DELCHAR", "BACKSPACE", "ERASEEOF", "NONE":
    default:
        return editor.BadOperand(v, w[1])
    }
    k = keyGiven(v, ctx, k)
    km.ForgetCmd(k)
    km.Fn[k] = f
    return editor.Succeed()
}

// SetVerify: Verify [ON|OFF] [[Hex] startcol endcol|*] ...
func SetVerify(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    stateSet := false
    state := false
    if len(w) > 0 {
        if b, ok := editor.Onoff(w[0]); ok {
            state = b
            stateSet = true
            w = w[1:]
        }
    }
    if len(w) == 0 {
        if !stateSet {
            return editor.MissingOperand(v)
        }
        v.VerifyOn = state
        return editor.Succeed()
    }
    var areas []editor.VArea
    for len(w) > 0 {
        x := w[0]
        w = w[1:]
        hex := false
        if utils.Abbrev(utils.Upper(x), "HEX", 1) {
            hex = true
            if len(w) == 0 {
                return editor.MissingOperand(v)
            }
            x = w[0]
            w = w[1:]
        }
        l, ok := editor.Number(x)
        if !ok || l <= 0 {
            return editor.BadOperand(v, x)
        }
        r := 0
        if len(w) > 0 {
            x = w[0]
            w = w[1:]
            if x != "*" {
                rr, ok := editor.Number(x)
                if !ok || rr < l {
                    return editor.BadOperand(v, x)
                }
                r = rr
            }
        }
        if editor.TooFar(v, l) || editor.TooFar(v, r) {
            return editor.Failed()
        }
        areas = append(areas, editor.VArea{Hex: hex, First: l, Last: r})
    }
    if len(areas) > 28 {
        return editor.Emsg(v, "Too many column pairs (28 at most)")
    }
    for _, a := range areas[:len(areas)-1] {
        if a.Last == 0 {
            return editor.BadOperand(v, "*")
        }
    }
    if stateSet {
        v.VerifyOn = state
    }
    var a editor.VArea
    found := false
    for _, x := range areas {
        if !x.Hex {
            a = x
            found = true
            break
        }
    }
    if !found {
        a = areas[0]
    }
    v.VerifyL = a.First
    v.VerifyR = a.Last
    if len(areas) == 1 && !areas[0].Hex {
        v.VerifyAreas = nil
    } else {
        v.VerifyAreas = areas
    }
    v.Hshift = 0
    return editor.Succeed()
}

func SetTextwrap(v *editor.View, s string) (string, bool) {
    if _, ok := editor.SetOnoff(v, s, &v.Textwrap, 0); !ok {
        return editor.Failed()
    }
    v.Hshift = 0
    return editor.Succeed()
}

// SetPrefix: PREfix ON|OFF|NULLS [Left|Right] | PREfix Synonym new old.
func SetPrefix(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    a := utils.Upper(w[0])
    if utils.Abbrev(a, "SYNONYM", 1) {
        if len(w) != 3 {
            return editor.Emsg(v, "PREFIX SYNONYM needs a new and an old name")
        }
        PrefixSyns[utils.Upper(w[1])] = utils.Upper(w[2])
        return editor.Succeed()
    }
    if utils.Abbrev(a, "NULLS", 1) {
        a = "NULLS"
    }
    if !(a == "ON" || a == "OFF" || a == "NULLS") || len(w) > 2 || (a == "OFF" && len(w) > 1) {
        return editor.BadOperand(v, s)
    }
    if a == "OFF" {
        v.Prefix = ""
        return editor.Succeed()
    }
    side := "LEFT"
    if len(w) > 1 {
        a = utils.Upper(w[1])
        if utils.Abbrev(a, "LEFT", 1) {
            side = "LEFT"
        } else if utils.Abbrev(a, "RIGHT", 1) {
            side = "RIGHT"
        } else {
            return editor.BadOperand(v, w[1])
        }
    }
    v.Prefix = side
    return editor.Succeed()
}

func SetNumber(v *editor.View, s string) (string, bool) { return editor.SetOnoff(v, s, &v.Number, 0) }

func SetShadow(v *editor.View, s string) (string, bool) { return editor.SetOnoff(v, s, &v.Shadow, 0) }

// SetSelect: SELect [+|-]n [target].
func SetSelect(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    sign, _ := sc.Any(utils.Cs("+-"))
    d, _ := sc.Many(utils.CsDigits)
    n, ok := editor.Number(d)
    if !ok {
        return editor.BadOperand(v, s)
    }
    t, ok := editor.TgtOptional(v, sc)
    if !ok {
        return editor.Failed()
    }
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    for _, l := range editor.ScopeLines(v, rg) {
        ln := v.Ln(l)
        switch sign {
        case "+":
            ln.Sel = ln.Sel + n
        case "-":
            ln.Sel = utils.Imax(0, ln.Sel-n)
        default:
            ln.Sel = n
        }
    }
    if !v.Stay {
        v.Cur = rg.Stayline
    }
    return editor.Succeed()
}

// RingMisc is the no-effect SET options that affect every file in
// the ring (the others are a view's, or RECFM a file's).
var RingMisc = map[string]string{}

// MiscOf is where no-effect SET option name is kept, for view v: the
// ring's (APL, ETMODE, FULLREAD, REMOTE, TEXT), the file's (RECFM), or
// the view's.
func MiscOf(v *editor.View, name string) map[string]string {
    switch name {
    case "APL", "ETMODE", "FULLREAD", "REMOTE", "TEXT":
        return RingMisc
    case "RECFM":
        if v.Fd.Misc == nil {
            v.Fd.Misc = map[string]string{}
        }
        return v.Fd.Misc
    }
    return v.Misc
}

// SetNoeffect: options that mean nothing here: accepted and remembered.
func SetNoeffect(v *editor.View, s string) (string, bool) {
    MiscOf(v, editor.SetCurrentOption)[editor.SetCurrentOption] = utils.TrimBoth(s)
    return editor.Succeed()
}

// SetNoeffectOnoff: an option that does nothing here, ON or OFF: kept,
// for QUERY, but nothing else.
func SetNoeffectOnoff(v *editor.View, s string) (string, bool) {
    if _, ok := editor.Onoff(utils.Upper(utils.TrimBoth(s))); !ok {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    return SetNoeffect(v, utils.Upper(utils.TrimBoth(s))) // (QUERY says ON, as typed or not)
}

// SetMacro: MACRO ON|OFF -- a macro of a command's (or prefix
// command's) name runs instead of it (kept with the settings QUERY
// shows as given, v.misc; read by command and prefixDo).
func SetMacro(v *editor.View, s string) (string, bool) { return SetNoeffectOnoff(v, s) }

// SetNoeffectImage: IMAGE ON|OFF|CANON, which does nothing here.
func SetNoeffectImage(v *editor.View, s string) (string, bool) {
    if w := utils.Upper(utils.TrimBoth(s)); w != "CANON" {
        return SetNoeffectOnoff(v, s)
    }
    return SetNoeffect(v, "CANON")
}

// SetCurline: CURLine [ON] M[+n|-n] | [+|-]n.
func SetCurline(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) > 0 && utils.Upper(w[0]) == "ON" {
        w = w[1:]
    }
    if len(w) != 1 {
        return editor.BadOperand(v, s)
    }
    if _, ok := screen.SpecRow(w[0], 24); !ok {
        return editor.BadOperand(v, s)
    }
    v.Curline = utils.Upper(w[0])
    return editor.Succeed()
}

// SetMsgline: MSGLine ON pos [p] [Overlay] | OFF.
func SetMsgline(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    a := utils.Upper(w[0])
    w = w[1:]
    if a == "OFF" {
        if len(w) > 0 {
            return editor.BadOperand(v, w[0])
        }
        v.Msgoff = true
        return editor.Succeed()
    }
    if a == "ON" {
        if len(w) == 0 {
            return editor.MissingOperand(v)
        }
        a = utils.Upper(w[0])
        w = w[1:]
    }
    if _, ok := screen.SpecRow(a, 24); !ok {
        return editor.BadOperand(v, a)
    }
    p := a
    n := 1
    ov := false
    for _, x := range w {
        a = utils.Upper(x)
        if k, ok := editor.Number(a); ok && k > 0 {
            n = k
            continue
        }
        if utils.Abbrev(a, "OVERLAY", 1) {
            ov = true
        } else {
            return editor.BadOperand(v, a)
        }
    }
    v.Msgpos = p
    v.Msgline = n
    v.Msgoverlay = ov
    v.Msgoff = false
    return editor.Succeed()
}

// SetMsgmode: MSGMode ON|OFF [Short|Long] -- the second taken, and let
// be (messages are shown in full).
func SetMsgmode(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 2 && !utils.Abbrev(w[1], "SHORT", 1) && !utils.Abbrev(w[1], "LONG", 1) {
        return editor.BadOperand(v, w[1])
    }
    return editor.SetOnoff(v, s, &v.Msgmode, 1)
}

func SetNondisp(v *editor.View, s string) (string, bool) {
    s = utils.TrimBoth(s)
    if s == "" {
        s = " " // (no operand: a blank)
    }
    if len(s) != 1 {
        return editor.BadOperand(v, s)
    }
    // (kept as the terminal is sent it: UTF-8, not the file's byte)
    editor.NondispChar = editor.ToUTF8(v, s)
    return editor.Succeed()
}

// SetLinend: LINENd ON [char] | OFF.
func SetLinend(v *editor.View, s string) (string, bool) {
    return setOnChar(v, s, &v.Linend, "#", nil)
}

// SetRegex: REGex ON|OFF [char].
func SetRegex(v *editor.View, s string) (string, bool) {
    return setOnChar(v, s, &v.Rxchar, "`", func(c string) string {
        // (nor \, the expressions' own escape)
        if utils.Cs(" +-:.*~^&|\xAC\\").Union(utils.CsDigits).Has(c[0]) {
            return "Invalid regular expression character: " + c
        }
        return ""
    })
}

// setOnChar sets an ON [char] | OFF option through ptr from operand s:
// "" for OFF, def for ON, the character for ON char -- unless bad (if
// given) says why it cannot be one.
func setOnChar(v *editor.View, s string, ptr *string, def string, bad func(string) string) (string, bool) {
    w := editor.WordList(s)
    if len(w) > 0 {
        switch utils.Upper(w[0]) {
        case "OFF":
            if len(w) == 1 {
                *ptr = ""
                return editor.Succeed()
            }
        case "ON":
            if len(w) == 1 {
                *ptr = def
                return editor.Succeed()
            }
            if len(w) == 2 && len(w[1]) == 1 {
                if bad != nil {
                    if why := bad(w[1]); why != "" {
                        return editor.Emsg(v, why)
                    }
                }
                *ptr = w[1]
                return editor.Succeed()
            }
        }
    }
    return editor.BadOperand(v, s)
}

// SetCursor: CURSor INSERT|OVERTYPE BLOCK|UNDERLINE|BAR [BLINK|STEADY].
func SetCursor(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) < 2 {
        return editor.MissingOperand(v)
    }
    if len(w) > 3 {
        return editor.BadOperand(v, s)
    }
    var m, shape, blink string
    if utils.Abbrev(w[0], "INSERT", 3) {
        m = "INSERT"
    } else if utils.Abbrev(w[0], "OVERTYPE", 4) {
        m = "OVERTYPE"
    } else {
        return editor.BadOperand(v, w[0])
    }
    if utils.Abbrev(w[1], "BLOCK", 5) {
        shape = "BLOCK"
    } else if utils.Abbrev(w[1], "UNDERLINE", 5) {
        shape = "UNDERLINE"
    } else if utils.Abbrev(w[1], "BAR", 3) {
        shape = "BAR"
    } else {
        return editor.BadOperand(v, w[1])
    }
    if len(w) < 3 || utils.Abbrev(w[2], "BLINK", 5) {
        blink = "BLINK"
    } else if utils.Abbrev(w[2], "STEADY", 6) {
        blink = "STEADY"
    } else {
        return editor.BadOperand(v, w[2])
    }
    screen.CursorShapes()[m] = [2]string{shape, blink}
    return editor.Succeed()
}

// SetCmdline: CMDline ON | TOP | BOTTOM | OFF.
func SetCmdline(v *editor.View, s string) (string, bool) {
    s = utils.TrimBoth(s)
    a := utils.Upper(s)
    switch {
    case utils.Abbrev(a, "ON", 1):
        v.Cmdline = "ON"
    case utils.Abbrev(a, "OFF", 2):
        v.Cmdline = "OFF"
    case utils.Abbrev(a, "TOP", 1):
        v.Cmdline = "TOP"
    case utils.Abbrev(a, "BOTTOM", 1):
        v.Cmdline = "BOTTOM"
    default:
        return editor.BadOperand(v, s)
    }
    if v.Cmdline != "OFF" {
        v.Cursor = editor.FieldCursor(editor.Fid(editor.FkCmd), 1)
    }
    return editor.Succeed()
}

// SetTrailing: TRAILing ON|OFF|REMOVE|SINGLE|EMPTY.
func SetTrailing(v *editor.View, s string) (string, bool) {
    s = utils.TrimBoth(s)
    a := utils.Upper(s)
    switch {
    case utils.Abbrev(a, "ON", 2):
        v.Fd.Trailing = "ON"
    case utils.Abbrev(a, "OFF", 2):
        v.Fd.Trailing = "OFF"
    case utils.Abbrev(a, "REMOVE", 1):
        v.Fd.Trailing = "REMOVE"
    case utils.Abbrev(a, "SINGLE", 1):
        v.Fd.Trailing = "SINGLE"
    case utils.Abbrev(a, "EMPTY", 1):
        v.Fd.Trailing = "EMPTY"
    default:
        return editor.BadOperand(v, s)
    }
    return editor.Succeed()
}

// SetMouse: SET MOUSE ON|OFF | button function|COMMAND text -- the mouse
// used (or not), or what a button or the wheel does.
func SetMouse(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    w0 := utils.Upper(sc.UptoOrEnd(utils.CsBlank))
    if w0 == "" {
        return editor.MissingOperand(v)
    }
    if w0 == "ON" || w0 == "OFF" {
        sc.Blanks()
        if !sc.AtEnd() {
            return editor.BadOperand(v, sc.TabEnd())
        }
        screen.SetMouse(w0 == "ON")
        return editor.Succeed()
    }
    canon, ok := screen.MouseKeyCanon(w0, true)
    if !ok {
        return editor.BadOperand(v, w0)
    }
    sc.Blanks()
    if sc.AtEnd() {
        return SetKey(v, canon)
    }
    rest := sc.TabEnd()
    sr := utils.Scan(rest)
    f, _ := sr.Many(utils.CsLetters)
    if utils.Upper(f) == "KEYDEF" && wordEnds(sr.Rest()) {
        return SetKeydef(v, canon+" "+sr.TabEnd())
    }
    return SetKey(v, canon+" "+rest)
}

// SetTabs: TABs col1 col2 ...
func SetTabs(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    var t []int
    last := 0
    for _, x := range w {
        n, ok := editor.Number(x)
        if !ok || n <= last {
            return editor.BadOperand(v, x)
        }
        if editor.TooFar(v, n) {
            return editor.Failed()
        }
        t = append(t, n)
        last = n
    }
    v.Tabs = t
    return editor.Succeed()
}

// SetCtlchar: CTLchar c Escape | c OFF | OFF | c [Protect|Noprotect]
// [color] [exthi] [High|Nohigh|Invisible] [PSx] -- control characters for
// reserved lines, as XEDIT's: the escape character c followed by a
// control character shows what comes after it as that one says (PSx is
// taken, and does nothing).
func SetCtlchar(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    if len(w) == 1 && utils.Upper(w[0]) == "OFF" {
        v.CtlEsc, v.Ctl = "", nil
        return editor.Succeed()
    }
    if len(w[0]) != 1 {
        return editor.BadOperand(v, w[0])
    }
    c := w[0][0]
    if len(w) == 1 {
        return editor.MissingOperand(v)
    }
    if len(w) == 2 {
        switch u := utils.Upper(w[1]); {
        case utils.Abbrev(u, "ESCAPE", 1):
            v.CtlEsc = w[0]
            return editor.Succeed()
        case u == "OFF":
            delete(v.Ctl, c)
            if v.CtlEsc == w[0] {
                v.CtlEsc = ""
            }
            return editor.Succeed()
        }
    }
    d := &editor.CtlChar{Prot: true, C: editor.NewColor("DEFAULT", "NONE", false)}
    var rest []string
    for _, x := range w[1:] {
        switch u := utils.Upper(x); {
        case utils.Abbrev(u, "PROTECT", 1):
            d.Prot = true
        case utils.Abbrev(u, "NOPROTECT", 1) && !utils.Abbrev(u, "NOHIGH", 3) && !utils.Abbrev(u, "NONE", 3):
            d.Prot = false
        case utils.Abbrev(u, "INVISIBLE", 1):
            d.Invisible = true
        default:
            rest = append(rest, x)
        }
    }
    if r := editor.ParseColor(rest, d.C, false); len(r) > 0 {
        return editor.BadOperand(v, r[0])
    }
    if _, had := v.Ctl[c]; !had && len(v.Ctl) >= 63 {
        return editor.Emsg(v, "Cannot define more than 63 CTLCHARs")
    }
    if v.Ctl == nil {
        v.Ctl = map[byte]*editor.CtlChar{}
    }
    v.Ctl[c] = d
    return editor.Succeed()
}

// SetLinejoin: LINEJoin ON|OFF -- in the text, Enter with insert mode on
// splits the line at the cursor, Del at or past the end of a line joins
// the next one, Backspace in its first column joins it to the line above
// (OFF, the default: XEDIT's -- Enter goes to the next line, and Del and
// Backspace stop at the ends of the line).  The file's, as INDENT is.
func SetLinejoin(v *editor.View, s string) (string, bool) {
    return editor.SetOnoff(v, s, &v.Fd.LineJoin, 0)
}

// SetIndent: INDent n|AUTO|OFF -- the size of an indentation level, for
// the tab keys (TABKEY, SOS TABF and TABB go level by level) and
// AUTOINDENT; AUTO guesses it from the file; OFF (the default): the tab
// keys go by the TABS columns.  The file's, as TABSIN is.
func SetIndent(v *editor.View, s string) (string, bool) {
    a := utils.Upper(utils.TrimBoth(s))
    switch {
    case a == "":
        return editor.MissingOperand(v)
    case a == "OFF":
        v.Fd.Indent = 0
    case utils.Abbrev(a, "AUTO", 1):
        v.Fd.Indent = -1
    default:
        n, ok := editor.Number(a)
        if !ok || n <= 0 {
            return editor.BadOperand(v, s)
        }
        if editor.TooFar(v, n) {
            return editor.Failed()
        }
        v.Fd.Indent = n
    }
    return editor.Succeed()
}

// SetTabsin: TABSIn ON|OFF [n].
func SetTabsin(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return editor.BadOperand(v, s)
    }
    on, ok := editor.Onoff(w[0])
    if !ok {
        return editor.BadOperand(v, s)
    }
    n := 8
    if v.Fd.Tabsin != 0 {
        n = v.Fd.Tabsin
    }
    if len(w) == 2 {
        k, ok := editor.Number(w[1])
        if !ok || k <= 0 {
            return editor.BadOperand(v, w[1])
        }
        if editor.TooFar(v, k) {
            return editor.Failed()
        }
        n = k
    }
    if on && v.Fd.Tabsin == 0 {
        for _, l := range v.Fd.Lines {
            if strings.Contains(l.Text, editor.TAB_FILL) {
                return editor.Emsg(v, "TABSIN ON is not possible: the file has byte FF")
            }
        }
    }
    // (the fillers of the old setting taken out, the new one's put in:
    // with TABSIN OFF byte FF is a character, not to be taken out)
    old := v.Fd.Tabsin
    if on {
        v.Fd.Tabsin = n
    } else {
        v.Fd.Tabsin = 0
    }
    for l := 1; l <= v.Nl(); l++ {
        t := v.Lt(l)
        if old != 0 {
            t = editor.TabCompress(t)
        }
        v.Ln(l).Text = editor.TabExpand(v, t)
        editor.LineChanged(v, l)
    }
    if v.Codec != nil {
        v.Codec.Ff = v.Fd.Tabsin == 0
    }
    return editor.Succeed()
}

func SetTabdisplay(v *editor.View, s string) (string, bool) {
    return editor.SetOnoff(v, s, &v.Tabdisplay, 0)
}

// SetTrunc: TRunc n|*.
func SetTrunc(v *editor.View, s string) (string, bool) {
    s = utils.TrimBoth(s)
    if s == "*" {
        v.Trunc = 0
        return editor.Succeed()
    }
    n, ok := editor.Number(s)
    if !ok || n <= 0 {
        return editor.BadOperand(v, s)
    }
    if editor.TooFar(v, n) {
        return editor.Failed()
    }
    v.Trunc = n
    return editor.Succeed()
}

// SetLastlorc: SET LASTLORC [line].
func SetLastlorc(v *editor.View, s string) (string, bool) {
    v.Lastlorc = utils.TrimLeft(s)
    return editor.Succeed()
}

// SetSpill: SPILL OFF|ON|WORD.
func SetSpill(v *editor.View, s string) (string, bool) {
    switch utils.Upper(utils.TrimBoth(s)) {
    case "OFF":
        v.Spill = ""
    case "ON":
        v.Spill = "ON"
    case "WORD":
        v.Spill = "WORD"
    default:
        return editor.BadOperand(v, s)
    }
    return editor.Succeed()
}

// SetColor: COLOR area|* [color] [exthi] [High|NOHigh] [PSn].
func SetColor(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) < 2 {
        return editor.MissingOperand(v)
    }
    a := utils.Upper(w[0])
    w = w[1:]
    var areas []string
    if a == "*" {
        for _, x := range editor.ColorAreas {
            areas = append(areas, x.Name)
        }
    } else {
        found := false
        for _, x := range editor.ColorAreas {
            if len(a) >= x.Min && len(a) <= len(x.Name) && x.Name[:len(a)] == a {
                areas = append(areas, x.Name)
                found = true
                break
            }
        }
        if !found {
            return editor.BadOperand(v, a)
        }
    }
    // (checked first: a color with a bad word in it changes nothing)
    if rest := editor.ParseColor(w, &editor.Color{}, false); len(rest) > 0 {
        return editor.BadOperand(v, rest[0])
    }
    for _, area := range areas {
        var c *editor.Color
        if editor.ColorsOf(v)[area] != nil {
            c = editor.ColorsOf(v)[area].Copy()
        } else {
            c = editor.NewColor("DEFAULT", "NONE", false)
        }
        editor.ParseColor(w, c, false)
        editor.ColorsOf(v)[area] = c
    }
    return editor.Succeed()
}

// SetSyncolor: SYNCOLor class|* [color] [ON color] [exthi] [High|NOHigh].
func SetSyncolor(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) < 2 {
        return editor.MissingOperand(v)
    }
    a := utils.Upper(w[0])
    w = w[1:]
    var names []string
    if a == "*" {
        // (each class once: it may have a color set and a grammar's)
        for k := range editor.Syncolors {
            names = append(names, k)
        }
        for k := range editor.SynDefcolors {
            if editor.Syncolors[k] == nil {
                names = append(names, k)
            }
        }
        sort.Strings(names)
    } else {
        names = []string{a}
    }
    if len(w) == 1 && utils.Upper(w[0]) == "OFF" {
        for _, n := range names {
            delete(editor.Syncolors, n)
        }
        return editor.Succeed()
    }
    // (checked first: a color with a bad word in it changes nothing)
    if rest := editor.ParseColor(w, &editor.Color{}, false); len(rest) > 0 {
        return editor.BadOperand(v, rest[0])
    }
    for _, n := range names {
        var c *editor.Color
        if editor.Syncolors[n] != nil {
            c = editor.Syncolors[n].Copy()
        } else if editor.SynDefcolors[n] != nil {
            c = editor.SynDefcolors[n].Copy()
        } else {
            c = editor.NewColor("DEFAULT", "NONE", false)
        }
        editor.ParseColor(w, c, false)
        editor.Syncolors[n] = c
    }
    return editor.Succeed()
}

// SetReserved: RESERVED M[+n|-n]|n [color...] text | ... OFF.
func SetReserved(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    spec := utils.Upper(sc.UptoOrEnd(utils.CsBlank))
    sc.Blanks()
    text := sc.TabEnd()
    if spec == "" {
        return editor.MissingOperand(v)
    }
    if _, ok := screen.SpecRow(spec, 24); !ok {
        return editor.BadOperand(v, spec)
    }
    if utils.Upper(utils.Trim(text)) == "OFF" {
        delete(v.Reserved, spec)
        return editor.Succeed()
    }
    c := editor.NewColor("DEFAULT", "NONE", false)
    w := editor.WordList(text)
    n := len(w)
    w = editor.ParseColor(w, c, true)
    for i := 0; i < n-len(w); i++ {
        t := utils.Scan(text)
        t.Blanks()
        t.UptoOrEnd(utils.CsBlank)
        t.Blanks()
        text = t.TabEnd()
    }
    v.Reserved[spec] = editor.Reserved{C: c, Text: text}
    return editor.Succeed()
}

// SetSynonym: SYNonym ON|OFF | SYNonym [LINEND char] newname [n] definition.
func SetSynonym(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    a, _ := sc.Many(utils.CsLetters)
    a = utils.Upper(a)
    if utils.Trim(sc.Rest()) == "" && (a == "ON" || a == "OFF") {
        v.SynonymOff = a == "OFF"
        return editor.Succeed()
    }
    lchar := ""
    // (LINEND as a word on its own: a synonym LINEND2 is a name)
    if utils.Abbrev(a, "LINEND", 5) && !sc.AtEnd() && sc.Peek() == ' ' {
        sc.Blanks()
        c, ok := sc.Move(1)
        if !ok {
            return editor.MissingOperand(v)
        }
        lchar = c
        sc.Blanks()
        a = utils.Upper(sc.UptoOrEnd(utils.CsBlank))
    } else {
        a += utils.Upper(sc.UptoOrEnd(utils.CsBlank))
    }
    name := a
    sc.Blanks()
    p := sc.Pos
    d, hasD := sc.Many(utils.CsDigits)
    n, hasN := 0, false
    if hasD && !sc.AtEnd() && sc.Peek() == ' ' {
        sc.Blanks()
        if !sc.AtEnd() {
            if k, ok := editor.Number(d); ok {
                n, hasN = k, true
            }
        } else {
            sc.Pos = p
        }
    } else {
        sc.Pos = p
    }
    sc.Blanks()
    def := utils.Trim(sc.TabEnd())
    if name == "" {
        return editor.MissingOperand(v)
    }
    name = strings.ToUpper(editor.ToUTF8(v, name))
    if def == "" {
        RemoveSynonym(name)
        return editor.Succeed()
    }
    nrunes := utf8.RuneCountInString(name)
    min := nrunes
    if hasN && n == 0 {
        return editor.BadOperand(v, "0") // (an abbreviation of no letters)
    }
    if hasN {
        // (longer than the name: refused)
        if n > nrunes {
            return editor.Emsg(v, "Synonym abbreviation too large")
        }
        min = n
    }
    PutSynonym(&editor.Synonym{Name: name, Min: min, Def: editor.ToUTF8(v, def), Linend: editor.ToUTF8(v, lchar)})
    return editor.Succeed()
}

// SetBackup: BACKUp ON [suffix] | OFF.
func SetBackup(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) > 0 {
        switch utils.Upper(w[0]) {
        case "OFF":
            if len(w) == 1 {
                v.Fd.Backup = ""
                return editor.Succeed()
            }
        case "ON":
            if len(w) <= 2 {
                if len(w) == 2 {
                    v.Fd.Backup = w[1]
                } else {
                    v.Fd.Backup = ".bak"
                }
                return editor.Succeed()
            }
        }
    }
    return editor.BadOperand(v, s)
}

func SetTimecheck(v *editor.View, s string) (string, bool) {
    return editor.SetOnoff(v, s, &v.Fd.Timecheck, 0)
}

// SetRange: RANge target1 target2.
func SetRange(v *editor.View, s string) (string, bool) {
    if utils.Trim(s) == "" {
        v.RangeLo, v.RangeHi = 0, 0
        return editor.Succeed()
    }
    t1, t2, ok := twoTargets(v, s)
    if !ok {
        return editor.Failed()
    }
    saveLo, saveHi := v.RangeLo, v.RangeHi
    v.RangeLo, v.RangeHi = 0, 0
    r1 := editor.FindTarget(v, t1)
    r2 := editor.FindTarget(v, t2)
    if r1.Rc == 2 || r2.Rc == 2 {
        v.RangeLo, v.RangeHi = saveLo, saveHi
        return editor.Emsg(v, "Target not found")
    }
    // (an empty file: a range past Top of File, -* * say, is all of it,
    // as lines are added too)
    if v.Nl() == 0 && utils.Imax(r1.Line, r2.Line) > 0 {
        return editor.Succeed()
    }
    lo := utils.Imax(1, utils.Imin(r1.Line, r2.Line))
    hi := utils.Imin(v.Nl(), utils.Imax(r1.Line, r2.Line))
    if lo > hi {
        v.RangeLo, v.RangeHi = saveLo, saveHi
        return editor.Emsg(v, "No lines in range")
    }
    if lo == 1 && hi == v.Nl() {
        return editor.Succeed()
    }
    v.RangeLo = lo
    v.RangeHi = hi
    if !(editor.Tofl(v) <= v.Cur && v.Cur <= editor.Eofl(v)) {
        v.Cur = editor.Tofl(v)
    }
    return editor.Succeed()
}

func SetVarblank(v *editor.View, s string) (string, bool) {
    return editor.SetOnoff(v, s, &v.Varblank, 0)
}

// SetSpan: SPAN ON|OFF [Blank|Noblank [n|*]].
func SetSpan(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if !(1 <= len(w) && len(w) <= 3) {
        return editor.BadOperand(v, s)
    }
    state, ok := editor.Onoff(w[0])
    if !ok {
        return editor.BadOperand(v, s)
    }
    blank := v.SpanBlank
    n := v.SpanN
    if len(w) >= 2 {
        b := utils.Upper(w[1])
        if utils.Abbrev(b, "BLANK", 1) {
            blank = true
        } else if utils.Abbrev(b, "NOBLANK", 1) {
            blank = false
        } else {
            return editor.BadOperand(v, w[1])
        }
    }
    if len(w) >= 3 {
        if w[2] == "*" {
            n = 0
        } else {
            k, ok := editor.Number(w[2])
            if !ok || k <= 1 {
                return editor.BadOperand(v, w[2])
            }
            n = k
        }
    }
    v.SpanOn = state
    v.SpanBlank = blank
    v.SpanN = n
    return editor.Succeed()
}

func SetStay(v *editor.View, s string) (string, bool) { return editor.SetOnoff(v, s, &v.Stay, 0) }

// SetArbchar: ARBchar ON|OFF [char] or ARBchar char.
func SetArbchar(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 || len(w) > 2 {
        return editor.BadOperand(v, s)
    }
    if state, ok := editor.Onoff(w[0]); ok {
        if len(w) == 2 {
            if len(w[1]) != 1 {
                return editor.BadOperand(v, w[1])
            }
            v.ArbChar = w[1]
        }
        v.ArbOn = state
        return editor.Succeed()
    }
    if len(w) == 1 && len(w[0]) == 1 {
        v.ArbChar = w[0]
        return editor.Succeed()
    }
    return editor.BadOperand(v, s)
}

// SetCase: CASE Mixed|Uppercase [Respect|Ignore].
func SetCase(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return editor.BadOperand(v, s)
    }
    a := utils.Upper(w[0])
    if utils.Abbrev(a, "MIXED", 1) {
        v.CaseUpper = false
    } else if utils.Abbrev(a, "UPPERCASE", 1) {
        v.CaseUpper = true
    } else {
        return editor.BadOperand(v, w[0])
    }
    if len(w) > 1 {
        b := utils.Upper(w[1])
        if utils.Abbrev(b, "RESPECT", 1) {
            v.CaseIgnore = false
        } else if utils.Abbrev(b, "IGNORE", 1) {
            v.CaseIgnore = true
        } else {
            return editor.BadOperand(v, w[1])
        }
    }
    return editor.Succeed()
}

// SetZone: ZONE first last|*.
func SetZone(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) != 2 {
        return editor.BadOperand(v, s)
    }
    l, ok := editor.Number(w[0])
    if !ok {
        return editor.BadOperand(v, w[0])
    }
    r := 0
    if w[1] != "*" {
        r, ok = editor.Number(w[1])
        if !ok {
            return editor.BadOperand(v, w[1])
        }
        if r < l {
            return editor.BadOperand(v, s)
        }
    }
    if l < 1 {
        return editor.BadOperand(v, s)
    }
    if editor.TooFar(v, l) || editor.TooFar(v, r) {
        return editor.Failed()
    }
    v.ZoneL = l
    v.ZoneR = r
    return editor.Succeed()
}

// SetPoint: POINT .name [OFF].
func SetPoint(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if !(1 <= len(w) && len(w) <= 2) || w[0][0] != '.' || len(w[0]) < 2 {
        return editor.BadOperand(v, s)
    }
    name := utils.Upper(w[0][1:])
    if utils.HasAny(utils.CsLetters.Union(utils.CsDigits).Not(), name) {
        return editor.Emsg(v, "Invalid line name: "+w[0])
    }
    if len(w) == 2 {
        if utils.Upper(w[1]) != "OFF" {
            return editor.BadOperand(v, w[1])
        }
        if _, ok := v.Points[name]; !ok {
            return editor.Emsg(v, "Named line not found: "+w[0])
        }
        delete(v.Points, name)
        return editor.Succeed()
    }
    v.Points[name] = v.Cur
    return editor.Succeed()
}

// FirstRaw is the first line of v's file as on disk, and whether there
// is one.
func FirstRaw(v *editor.View) (string, bool) {
    if v.Nl() == 0 {
        return "", false
    }
    return editor.RawText(v, v.Lt(1)), true
}

// SetSyntax: SYNTax OFF | AUTO | name | RELOAD.
func SetSyntax(v *editor.View, s string) (string, bool) {
    a := utils.Upper(utils.TrimBoth(s))
    if a == "" {
        return editor.MissingOperand(v)
    }
    if a == "RELOAD" {
        syntax.Init()
        for _, m := range syntax.Errors {
            editor.Msg(v, m)
        }
        done := map[*editor.FData]bool{}
        vs := editor.Ring
        if vs == nil {
            vs = []*editor.View{v}
        }
        for _, w := range vs {
            if done[w.Fd] {
                continue
            }
            done[w.Fd] = true
            name := ""
            if syntax.Of(w.Fd) != nil {
                name = syntax.Of(w.Fd).Name
            }
            var syn *syntax.Syntax
            if w.Fd.SynAuto {
                f, has := FirstRaw(w)
                syn = syntax.For(w.Fname, f, has)
            } else if name != "" {
                syn = syntax.Named(name)
            }
            syntax.Use(w, syn)
        }
        editor.Msg(v, utils.Itoa(len(syntax.Syntaxes))+" syntax(es) loaded")
        return editor.Succeed()
    }
    if a == "OFF" {
        v.Fd.SynAuto = false
        syntax.Use(v, nil)
        return editor.Succeed()
    }
    if a == "AUTO" {
        v.Fd.SynAuto = true
        f, has := FirstRaw(v)
        syntax.Use(v, syntax.For(v.Fname, f, has))
        return editor.Succeed()
    }
    syn := syntax.Named(a)
    if syn == nil {
        return editor.BadOperand(v, s)
    }
    v.Fd.SynAuto = false
    syntax.Use(v, syn)
    return editor.Succeed()
}

func fKey(opt, rest string) bool {
    return utils.Upper(opt) == "F" && rest != "" && rest[0] >= '1' && rest[0] <= '9'
}

func init() { editor.SetSyntax = SetSyntax }
