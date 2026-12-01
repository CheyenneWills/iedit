// SET options.
//
// Each option is [name, minimum abbreviation, function].  The function is
// called with the view and the operand string; it puts a message and
// fails on an error.  Most options may be given without the
// word SET.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "sort"
    "strings"
    "unicode/utf8"
)

var (
    setOptions       []cmdEntry
    setCurrentOption string
)

// setInit makes the table of SET options: each name, its shortest
// abbreviation and the function that sets it.
func setInit() {
    setOptions = []cmdEntry{
        {"APL", 3, setNoeffectOnoff},
        {"ARBCHAR", 3, setArbchar},
        {"COLOR", 5, setColor},
        {"COLOUR", 6, setColor},
        {"CMDLINE", 3, setCmdline},
        {"CLIPBOARD", 4, setClipboard},
        {"CURLINE", 4, setCurline},
        {"CURSOR", 4, setCursor},
        {"CURDIR", 4, setCurdir},
        {"ETMODE", 6, setNoeffectOnoff},
        {"FULLREAD", 4, setNoeffectOnoff},
        {"IMAGE", 2, setNoeffectImage},
        {"IMPCMSCP", 3, setNoeffectOnoff},
        {"LINEND", 5, setLinend},
        {"AUTOINDENT", 5, setAutoindent},
        {"ALT", 3, setAlt},
        {"AUTOSAVE", 2, setAutosave},
        {"COLPTR", 4, setColptr},
        {"ENTER", 3, setEnter},
        {"HEX", 3, setHex},
        {"TABLINE", 4, setTabline},
        {"TOFEOF", 6, setTofeof},
        {"MASK", 4, setMask},
        {"GUTTER", 3, setGutter},
        {"FUZZY", 3, setFuzzy},
        {"REGEX", 3, setRegex},
        {"REXX", 4, setRexx},
        {"MACRO", 5, setNoeffectOnoff}, {"MACROPATH", 6, setMacropath},
        {"MSGLINE", 4, setMsgline},
        {"MSGMODE", 4, setMsgmode},
        {"NONDISP", 4, setNondisp},
        {"NULLS", 3, setNoeffectOnoff},
        {"RECFM", 4, setNoeffect},
        {"REMOTE", 4, setNoeffectOnoff},
        {"RANGE", 3, setRange},
        {"RESERVED", 5, setReserved},
        {"SERIAL", 3, setNoeffect},
        {"SIDCODE", 3, setNoeffect},
        {"SPILL", 5, setSpill},
        {"LASTLORC", 5, setLastlorc},
        {"HIGHLIGHT", 4, setHighlight},
        {"MOUSE", 5, setMouse},
        {"SYNONYM", 3, setSynonym},
        {"SYNTAX", 4, setSyntax},
        {"SYNCOLOR", 4, setSyncolor},
        {"SYNCOLOUR", 9, setSyncolor},
        {"TABS", 4, setTabs},
        {"TABSIN", 5, setTabsin}, {"INDENT", 3, setIndent}, {"LINEJOIN", 5, setLinejoin},
        {"CTLCHAR", 3, setCtlchar},
        {"TABDISPLAY", 4, setTabdisplay},
        {"TEXT", 4, setNoeffectOnoff},
        {"TIMECHECK", 5, setTimecheck},
        {"READONLY", 5, setReadonly},
        {"FNAME", 2, setFname}, {"FTYPE", 2, setFtype}, {"FMODE", 2, setFmode},
        {"STREAM", 3, setStream}, {"FILLER", 3, setFiller}, {"BFSLINE", 4, setBfsline},
        {"TITLE", 3, setTitle}, {"STAYOPEN", 8, setStayopen},
        {"TRAILING", 5, setTrailing},
        {"TRUNC", 2, setTrunc},
        {"BACKUP", 6, setBackup},
        {"CASE", 4, setCase},
        {"DISPLAY", 4, setDisplay},
        {"KEY", 3, setKey},
        {"KEYDEF", 4, setKeydef},
        {"LSP", 3, setLsp},
        {"SEMANTIC", 3, setSemantic},
        {"OCCURRENCES", 3, setOccurrences},
        {"IGIT", 4, setGit},
        {"SPELL", 5, setSpell}, {"SPELLCLASS", 6, setSpellclass},
        {"JOURNAL", 4, setJournal},
        {"NUMBER", 3, setNumber},
        {"PF", 2, setPf},
        {"PA", 2, setPa},
        {"POINT", 1, setPoint},
        {"PENDING", 4, setPending},
        {"PREFIX", 3, setPrefix},
        {"SCALE", 4, setScale},
        {"SCREEN", 3, setScreen},
        {"SCOPE", 5, setScope},
        {"SELECT", 3, setSelect},
        {"SHADOW", 4, setShadow},
        {"SHOWMATCH", 5, setShowmatch},
        {"SHOWCLASS", 6, setShowclass},
        {"SPAN", 4, setSpan},
        {"STAY", 4, setStay},
        {"TEXTWRAP", 5, setTextwrap},
        {"VARBLANK", 3, setVarblank},
        {"VERIFY", 1, setVerify},
        {"WRAP", 2, setWrap},
        {"ZONE", 1, setZone},
    }
}

// setLookup finds word (any case) in the SET options.
func setLookup(word string) *cmdEntry {
    w := upper(word)
    for i := range setOptions {
        c := &setOptions[i]
        if len(w) >= c.min && len(w) <= len(c.name) && c.name[:len(w)] == w {
            return c
        }
    }
    return nil
}

// setCommand: SET option operands -- the option looked up (its
// abbreviation) and set; an unknown option is said.
func setCommand(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    opt, _ := sc.Many(csLetters)
    rest := sc.TabEnd()
    if opt == "" {
        return emsg(v, "Missing SET option")
    }
    // (SET F5 is SET PF5: the keys as a PC keyboard names them)
    if fKey(opt, rest) {
        opt = "PF"
    }
    if c := setLookup(opt); c != nil {
        setCurrentOption = c.name
        return c.fn(v, rest)
    }
    return emsg(v, "Invalid SET option: "+opt)
}

// wordList splits s into blank-delimited words.
func wordList(s string) []string {
    w := []string{}
    sc := scan(s)
    for {
        sc.Blanks()
        if sc.AtEnd() {
            break
        }
        w = append(w, sc.UptoOrEnd(csBlank))
    }
    return w
}

// msg queues message s (in v.codec) for view v.
func msg(v *View, s string) {
    v.msgs = append(v.msgs, s)
    v.lastmsg = s
    v.lastmsgSet = true
}

// emsg queues error message s (in v.codec) for view v, and fails.
func emsg(v *View, s string) (string, bool) {
    msg(v, s)
    return failed()
}

// msgUTF8 converts UTF-8 text s into v.codec and queues it for view v.
func msgUTF8(v *View, s string) {
    msg(v, fromUTF8Or(v, s))
}

// emsgUTF8 converts UTF-8 text s into v.codec, queues it for view v, and fails.
func emsgUTF8(v *View, s string) (string, bool) {
    return emsg(v, fromUTF8Or(v, s))
}

// badOperand fails with the message "Invalid operand: x".
// (No operand at all is "Missing operand(s)".)
func badOperand(v *View, x string) (string, bool) {
    x = trimBoth(x)
    if x == "" {
        return missingOperand(v)
    }
    return emsg(v, "Invalid operand: "+x)
}

// missingOperand fails with the message "Missing operand(s)".
func missingOperand(v *View) (string, bool) {
    return emsg(v, "Missing operand(s)")
}

// onoff: ON or OFF; ok false if neither.
func onoff(word string) (bool, bool) {
    switch upper(word) {
    case "ON":
        return true, true
    case "OFF":
        return false, true
    }
    return false, false
}

// setOnoff sets an ON|OFF option through ptr from operand s; extra more
// words may follow.
func setOnoff(v *View, s string, ptr *bool, extra int) (string, bool) {
    w := wordList(s)
    if len(w) >= 1 && len(w) <= 1+extra {
        if b, ok := onoff(w[0]); ok {
            *ptr = b
            return succeed()
        }
    }
    return badOperand(v, s)
}

// setOnoffDo sets an ON|OFF option that takes more than a flag: set is
// called with the setting once operand s is found to be ON or OFF.
func setOnoffDo(v *View, s string, set func(on bool)) (string, bool) {
    a := trimBoth(s)
    if a == "" {
        return missingOperand(v)
    }
    on, ok := onoff(a)
    if !ok {
        return badOperand(v, a)
    }
    set(on)
    return succeed()
}

// setMask: MASK Immed [text] | MASK Define | MASK Modify.
func setMask(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    w, ok := sc.Many(csLetters)
    if !ok {
        return missingOperand(v)
    }
    w = upper(w)
    if abbrev(w, "IMMED", 1) {
        sc.Match(" ")
        v.mask = sc.TabEnd()
        return succeed()
    }
    if !sc.AtEnd() {
        return badOperand(v, trimBoth(s))
    }
    if abbrev(w, "DEFINE", 1) {
        c := scr.cols
        if c == 0 {
            c = 80
        }
        v.cmdtext = scaleText(v, c-6, 1)
    } else if abbrev(w, "MODIFY", 1) {
        v.cmdtext = v.mask
    } else {
        return badOperand(v, trimBoth(s))
    }
    v.maskdef = true
    return succeed()
}

func setTofeof(v *View, s string) (string, bool) { return setOnoff(v, s, &v.tofeof, 0) }

func setColptr(v *View, s string) (string, bool) { return setOnoff(v, s, &v.colptrOn, 0) }

// setHex: SET HEX ON|OFF -- at once for the targets of the commands
// after it (SUPERSET's FILLER X'20', say).
func setHex(v *View, s string) (string, bool) {
    r, ok := setOnoff(v, s, &v.hex, 0)
    tgtFor(v)
    return r, ok
}

// setTabline: TABLine ON|OFF [M[+n|-n]|[+|-]n].
func setTabline(v *View, s string) (string, bool) {
    w := wordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return badOperand(v, s)
    }
    state, ok := onoff(w[0])
    if !ok {
        return badOperand(v, s)
    }
    if len(w) == 2 {
        if _, ok := specRow(w[1], 24); !ok {
            return badOperand(v, w[1])
        }
        v.tablinePos = upper(w[1])
    }
    if state {
        v.tabline = v.tablinePos
    } else {
        v.tabline = ""
    }
    return succeed()
}

func setEnter(v *View, s string) (string, bool) { return setAidkey(v, s, "ENTER", 0) }

// setAlt: ALT n [p].
func setAlt(v *View, s string) (string, bool) {
    w := wordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return badOperand(v, s)
    }
    n, ok := integer(w[0])
    if !ok || n < 0 {
        return badOperand(v, w[0])
    }
    if len(w) == 2 {
        p, ok := integer(w[1])
        if !ok || p < 0 {
            return badOperand(v, w[1])
        }
        v.fd.alt = p
    }
    v.fd.altAuto = v.fd.alt - n
    return succeed()
}

// setAutosave: AUtosave n|OFF.
func setAutosave(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) != 1 {
        return badOperand(v, s)
    }
    if upper(w[0]) == "OFF" {
        v.autosave = 0
    } else {
        n, ok := integer(w[0])
        if !ok || n <= 0 {
            return badOperand(v, w[0])
        }
        v.autosave = n
    }
    return succeed()
}

func setWrap(v *View, s string) (string, bool) { return setOnoff(v, s, &v.wrap, 0) }

func setPf(v *View, s string) (string, bool) { return setAidkey(v, s, "PF", 24) }

func setPa(v *View, s string) (string, bool) { return setAidkey(v, s, "PA", 3) }

// setAidkey: SET PFn or PAn (kind PF or PA, keys 1 to most).
func setAidkey(v *View, s, kind string, most int) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    n := ""
    ni := 0
    if most != 0 {
        d, _ := sc.Many(csDigits)
        k, ok := number(d)
        if !ok {
            return emsg(v, "Invalid "+kind+" key: "+kind+s)
        }
        ni = k
        n = itoa(k)
    }
    sc.Blanks()
    p := sc.Pos
    w, _ := sc.Many(csLetters)
    w = upper(w)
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
    if trim(str) == "" {
        str = ""
    }
    if most > 0 && !(1 <= ni && ni <= most) {
        return emsg(v, "Invalid "+kind+" key: "+kind+n)
    }
    if str == "" && kind == "ENTER" && mode == "IGNORE" {
        // (XEDIT's behavior: Enter in the file area does nothing, not
        // even move the cursor; elsewhere it is Enter)
        keysOf(v)["ENTER"] = &PfDef{"IGNORE", ""}
    } else if str == "" {
        delete(keysOf(v), kind+n)
    } else {
        u := upper(str)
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
        keysOf(v)[kind+n] = &PfDef{mode, str}
    }
    // (the key that is this PF key -- S-F1 for PF13 -- loses what SET
    // KEY or KEYDEF gave it)
    if kind == "PF" {
        km := keymapOf(v)
        for k, a := range km.aid {
            if a == kind+n {
                delete(km.fn, k)
                delete(km.cmd, k)
                delete(km.sep, k)
            }
        }
    }
    return succeed()
}

// setDisplay: DISPlay n [m|*].
func setDisplay(v *View, s string) (string, bool) {
    w := wordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return badOperand(v, s)
    }
    lo, ok := number(w[0])
    if !ok || lo < 0 {
        return badOperand(v, w[0])
    }
    hi := lo
    if len(w) >= 2 {
        if w[1] == "*" {
            hi = -1
        } else {
            h, ok := number(w[1])
            if !ok || h < lo {
                return badOperand(v, w[1])
            }
            hi = h
        }
    }
    v.dispLo = lo
    v.dispHi = hi
    return succeed()
}

// setScale: SCALe ON|OFF [M[+n|-n]|[+|-]n].
func setScale(v *View, s string) (string, bool) {
    w := wordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return badOperand(v, s)
    }
    state, ok := onoff(w[0])
    if !ok {
        return badOperand(v, s)
    }
    if len(w) >= 2 {
        if _, ok := specRow(w[1], 24); !ok {
            return badOperand(v, w[1])
        }
        v.scalePos = upper(w[1])
    }
    if state {
        v.scale = v.scalePos
    } else {
        v.scale = ""
    }
    return succeed()
}

// setScope: SCOPE Display|All.
func setScope(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 1 {
        a := upper(w[0])
        if abbrev(a, "DISPLAY", 1) {
            v.scopeAll = false
            return succeed()
        }
        if abbrev(a, "ALL", 1) {
            v.scopeAll = true
            return succeed()
        }
    }
    return badOperand(v, s)
}

// setKey: KEY name [function] | KEY name COMMAND text.
// keyChordNote says what giving key (or chord) k something does to a
// key that starts chords: alone, it does nothing.
func keyChordNote(v *View, k string) {
    if p, _, ok := strings.Cut(k, ","); ok {
        if !keyChordStarts(keymapOf(v), p) {
            msg(v, keyBare(p)+" now starts chords: alone it does nothing")
        }
    } else if keyChordStarts(keymapOf(v), k) {
        msg(v, keyBare(k)+" starts chords: alone it does nothing")
    }
}

// setKeydef: KEYDEF name c commands -- key name runs the commands,
// separated by character c whatever LINEND is (as THE's DEFINE does
// with its LINEND character); KEYDEF name alone: the default again.
func setKeydef(v *View, s string) (string, bool) {
    ctx, s := keyContextSplit(s)
    sc := scan(s)
    sc.Blanks()
    k := canonKeyName(upper(sc.UptoOrEnd(csBlank)))
    if k == "" {
        return missingOperand(v)
    }
    sc.Blanks()
    if sc.AtEnd() {
        return setKey(v, strings.TrimSpace(ctx+" "+k))
    }
    if e := keyName(k); e != "" {
        return emsg(v, e)
    }
    c, _ := sc.Move(1)
    if !sc.AtEnd() && !sc.Match(" ") {
        return badOperand(v, s)
    }
    cmd := trimBoth(sc.TabEnd())
    if cmd == "" {
        return missingOperand(v)
    }
    km := keymapOf(v)
    k = keyGiven(v, ctx, k)
    keyChordNote(v, k)
    delete(km.fn, k)
    km.cmd[k] = cmd
    km.sep[k] = c
    return succeed()
}

// keyGiven: key k is being given something for context ctx ("" for
// everywhere); the name it is kept under (CMDLINE:A-UP).  For
// everywhere, the PF key it is loses its own setting, and the contexts'
// initial settings for it go (SET KEY ENTER: Enter is ENTER in the text
// too, as on XEDIT); settings given for a context stay.
func keyGiven(v *View, ctx, k string) string {
    if ctx != "" {
        return ctx + ":" + k
    }
    keyForgetAid(v, k)
    keyDropDefaults(v, k)
    return k
}

// keyDropDefaults takes away the contexts' settings for key k that are
// still the initial ones.
func keyDropDefaults(v *View, k string) {
    km, base := keymapOf(v), keymapOf(nil)
    for _, c := range keyContexts {
        q := c.name + ":" + k
        if f, ok := km.fn[q]; ok && base.fn[q] == f {
            delete(km.fn, q)
        }
        if x, ok := km.cmd[q]; ok && base.cmd[q] == x && km.sep[q] == base.sep[q] {
            delete(km.cmd, q)
            delete(km.sep, q)
        }
    }
}

// keyAid is the PF key that key k is (F5: PF5, S-F1: PF13), "" for
// another.  (Not the PA keys: given a command by SET KEY, Alt-1 is no
// longer PA1, the key that stops a macro.)
func keyAid(v *View, k string) string {
    if a := keymapOf(v).aid[k]; strings.HasPrefix(a, "PF") {
        return a
    }
    return ""
}

// keyForgetAid: key k is given a function or commands by SET KEY or
// KEYDEF, so the PF key it is has no setting of its own.
func keyForgetAid(v *View, k string) {
    if a := keyAid(v, k); a != "" {
        delete(keysOf(v), a)
    }
}

// setKey: SET KEY [context] name [function | COMMAND text | ...] -- what a
// key does (everywhere, or in one part of the screen); name alone puts it
// back.  The file's setting, as its PF keys are.
func setKey(v *View, s string) (string, bool) {
    km := keymapOf(v) // (the file's, as its PF keys are)
    ctx, s := keyContextSplit(s)
    {
        sc := scan(s)
        sc.Blanks()
        k := canonKeyName(upper(sc.UptoOrEnd(csBlank)))
        sc.Blanks()
        f, _ := sc.Many(csLetters)
        if upper(f) == "COMMAND" {
            sc.Blanks()
            cmd := sc.TabEnd()
            if trim(cmd) == "" {
                return missingOperand(v)
            }
            if e := keyName(k); e != "" {
                return emsg(v, e)
            }
            k = keyGiven(v, ctx, k)
            keyChordNote(v, k)
            delete(km.fn, k)
            delete(km.sep, k)
            km.cmd[k] = cmd
            return succeed()
        }
    }
    w := wordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return badOperand(v, s)
    }
    k := canonKeyName(upper(w[0]))
    if e := keyName(k); e != "" {
        return emsg(v, e)
    }
    if len(w) < 2 {
        // (for a context: its setting there goes, the key doing there
        // what it does everywhere)
        if ctx != "" {
            q := ctx + ":" + k
            delete(km.fn, q)
            delete(km.cmd, q)
            delete(km.sep, q)
            return succeed()
        }
        // (no function or command: the key's own -- Enter is Enter, UP
        // moves the cursor up)
        delete(km.fn, k)
        delete(km.cmd, k)
        delete(km.sep, k)
        keyDropDefaults(v, k)
        // (a PF key: its initial setting again)
        if a := keyAid(v, k); a != "" {
            if d := defaultPfkeys()[a]; d != nil {
                keysOf(v)[a] = &PfDef{d.mode, d.str}
            } else {
                delete(keysOf(v), a)
            }
        }
        return succeed()
    }
    f := upper(w[1])
    switch f {
    case "AREANEXT", "AREAPREV", "FIELDNEXT", "FIELDPREV", "TABCHAR", "RETURN", "UNDO",
        "CURSORUP", "CURSORDOWN", "CURSORLEFT", "CURSORRIGHT", "HOME", "END",
        "INSERTTOGGLE", "DELCHAR", "BACKSPACE", "ERASEEOF", "NONE":
    default:
        return badOperand(v, w[1])
    }
    k = keyGiven(v, ctx, k)
    delete(km.cmd, k)
    delete(km.sep, k)
    keyChordNote(v, k)
    km.fn[k] = f
    return succeed()
}

// setVerify: Verify [ON|OFF] [[Hex] startcol endcol|*] ...
func setVerify(v *View, s string) (string, bool) {
    w := wordList(s)
    stateSet := false
    state := false
    if len(w) > 0 {
        if b, ok := onoff(w[0]); ok {
            state = b
            stateSet = true
            w = w[1:]
        }
    }
    if len(w) == 0 {
        if !stateSet {
            return missingOperand(v)
        }
        v.verifyOn = state
        return succeed()
    }
    var areas []VArea
    for len(w) > 0 {
        x := w[0]
        w = w[1:]
        hex := false
        if abbrev(upper(x), "HEX", 1) {
            hex = true
            if len(w) == 0 {
                return missingOperand(v)
            }
            x = w[0]
            w = w[1:]
        }
        l, ok := number(x)
        if !ok || l <= 0 {
            return badOperand(v, x)
        }
        r := 0
        if len(w) > 0 {
            x = w[0]
            w = w[1:]
            if x != "*" {
                rr, ok := number(x)
                if !ok || rr < l {
                    return badOperand(v, x)
                }
                r = rr
            }
        }
        if tooFar(v, l) || tooFar(v, r) {
            return failed()
        }
        areas = append(areas, VArea{hex, l, r})
    }
    if len(areas) > 28 {
        return emsg(v, "Too many column pairs (28 at most)")
    }
    for _, a := range areas[:len(areas)-1] {
        if a.last == 0 {
            return badOperand(v, "*")
        }
    }
    if stateSet {
        v.verifyOn = state
    }
    var a VArea
    found := false
    for _, x := range areas {
        if !x.hex {
            a = x
            found = true
            break
        }
    }
    if !found {
        a = areas[0]
    }
    v.verifyL = a.first
    v.verifyR = a.last
    if len(areas) == 1 && !areas[0].hex {
        v.verifyAreas = nil
    } else {
        v.verifyAreas = areas
    }
    v.hshift = 0
    return succeed()
}

func setTextwrap(v *View, s string) (string, bool) {
    if _, ok := setOnoff(v, s, &v.textwrap, 0); !ok {
        return failed()
    }
    v.hshift = 0
    return succeed()
}

// setPrefix: PREfix ON|OFF|NULLS [Left|Right] | PREfix Synonym new old.
func setPrefix(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    a := upper(w[0])
    if abbrev(a, "SYNONYM", 1) {
        if len(w) != 3 {
            return emsg(v, "PREFIX SYNONYM needs a new and an old name")
        }
        prefixSyns[upper(w[1])] = upper(w[2])
        return succeed()
    }
    if abbrev(a, "NULLS", 1) {
        a = "NULLS"
    }
    if !(a == "ON" || a == "OFF" || a == "NULLS") || len(w) > 2 {
        return badOperand(v, s)
    }
    if a == "OFF" {
        v.prefix = ""
        return succeed()
    }
    side := "LEFT"
    if len(w) > 1 {
        a = upper(w[1])
        if abbrev(a, "LEFT", 1) {
            side = "LEFT"
        } else if abbrev(a, "RIGHT", 1) {
            side = "RIGHT"
        } else {
            return badOperand(v, w[1])
        }
    }
    v.prefix = side
    return succeed()
}

func setNumber(v *View, s string) (string, bool) { return setOnoff(v, s, &v.number, 0) }

func setShadow(v *View, s string) (string, bool) { return setOnoff(v, s, &v.shadow, 0) }

// setSelect: SELect [+|-]n [target].
func setSelect(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    sign, _ := sc.Any(cs("+-"))
    d, _ := sc.Many(csDigits)
    n, ok := number(d)
    if !ok {
        return badOperand(v, s)
    }
    t, ok := tgtOptional(v, sc)
    if !ok {
        return failed()
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    for _, l := range scopeLines(v, rg) {
        ln := v.ln(l)
        switch sign {
        case "+":
            ln.sel = ln.sel + n
        case "-":
            ln.sel = imax(0, ln.sel-n)
        default:
            ln.sel = n
        }
    }
    if !v.stay {
        v.cur = rg.stayline
    }
    return succeed()
}

// nondispChar is SET NONDISP's character: the ring's.
var nondispChar = "\""

// ringMisc is the no-effect SET options that affect every file in
// the ring (the others are a view's, or RECFM a file's).
var ringMisc = map[string]string{}

// miscOf is where no-effect SET option name is kept, for view v: the
// ring's (APL, ETMODE, FULLREAD, REMOTE, TEXT), the file's (RECFM), or
// the view's.
func miscOf(v *View, name string) map[string]string {
    switch name {
    case "APL", "ETMODE", "FULLREAD", "REMOTE", "TEXT":
        return ringMisc
    case "RECFM":
        if v.fd.misc == nil {
            v.fd.misc = map[string]string{}
        }
        return v.fd.misc
    }
    return v.misc
}

// setNoeffect: options that mean nothing here: accepted and remembered.
func setNoeffect(v *View, s string) (string, bool) {
    miscOf(v, setCurrentOption)[setCurrentOption] = trimBoth(s)
    return succeed()
}

// setNoeffectOnoff: an option that does nothing here, ON or OFF: kept,
// for QUERY, but nothing else.
func setNoeffectOnoff(v *View, s string) (string, bool) {
    if _, ok := onoff(upper(trimBoth(s))); !ok {
        return badOperand(v, trimBoth(s))
    }
    return setNoeffect(v, upper(trimBoth(s))) // (QUERY says ON, as typed or not)
}

// setNoeffectImage: IMAGE ON|OFF|CANON, which does nothing here.
func setNoeffectImage(v *View, s string) (string, bool) {
    if w := upper(trimBoth(s)); w != "CANON" {
        return setNoeffectOnoff(v, s)
    }
    return setNoeffect(v, "CANON")
}

// setCurline: CURLine [ON] M[+n|-n] | [+|-]n.
func setCurline(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) > 0 && upper(w[0]) == "ON" {
        w = w[1:]
    }
    if len(w) != 1 {
        return badOperand(v, s)
    }
    if _, ok := specRow(w[0], 24); !ok {
        return badOperand(v, s)
    }
    v.curline = upper(w[0])
    return succeed()
}

// setMsgline: MSGLine ON pos [p] [Overlay] | OFF.
func setMsgline(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    a := upper(w[0])
    w = w[1:]
    if a == "OFF" {
        if len(w) > 0 {
            return badOperand(v, w[0])
        }
        v.msgoff = true
        return succeed()
    }
    if a == "ON" {
        if len(w) == 0 {
            return missingOperand(v)
        }
        a = upper(w[0])
        w = w[1:]
    }
    if _, ok := specRow(a, 24); !ok {
        return badOperand(v, a)
    }
    p := a
    n := 1
    ov := false
    for _, x := range w {
        a = upper(x)
        if k, ok := number(a); ok && k > 0 {
            n = k
            continue
        }
        if abbrev(a, "OVERLAY", 1) {
            ov = true
        } else {
            return badOperand(v, a)
        }
    }
    v.msgpos = p
    v.msgline = n
    v.msgoverlay = ov
    v.msgoff = false
    return succeed()
}

// setMsgmode: MSGMode ON|OFF [Short|Long] -- the second taken, and let
// be (messages are shown in full).
func setMsgmode(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 2 && !abbrev(w[1], "SHORT", 1) && !abbrev(w[1], "LONG", 1) {
        return badOperand(v, w[1])
    }
    return setOnoff(v, s, &v.msgmode, 1)
}

func setNondisp(v *View, s string) (string, bool) {
    s = trimBoth(s)
    if s == "" {
        s = " " // (no operand: a blank)
    }
    if len(s) != 1 {
        return badOperand(v, s)
    }
    // (kept as the terminal is sent it: UTF-8, not the file's byte)
    nondispChar = toUTF8(v, s)
    return succeed()
}

// setLinend: LINENd ON [char] | OFF.
func setLinend(v *View, s string) (string, bool) {
    return setOnChar(v, s, &v.linend, "#", nil)
}

// setRegex: REGex ON|OFF [char].
func setRegex(v *View, s string) (string, bool) {
    return setOnChar(v, s, &v.rxchar, "`", func(c string) string {
        if cs(" +-:.*~^&|\xAC").Union(csDigits).Has(c[0]) {
            return "Invalid regular expression character: " + c
        }
        return ""
    })
}

// setOnChar sets an ON [char] | OFF option through ptr from operand s:
// "" for OFF, def for ON, the character for ON char -- unless bad (if
// given) says why it cannot be one.
func setOnChar(v *View, s string, ptr *string, def string, bad func(string) string) (string, bool) {
    w := wordList(s)
    if len(w) > 0 {
        switch upper(w[0]) {
        case "OFF":
            if len(w) == 1 {
                *ptr = ""
                return succeed()
            }
        case "ON":
            if len(w) == 1 {
                *ptr = def
                return succeed()
            }
            if len(w) == 2 && len(w[1]) == 1 {
                if bad != nil {
                    if why := bad(w[1]); why != "" {
                        return emsg(v, why)
                    }
                }
                *ptr = w[1]
                return succeed()
            }
        }
    }
    return badOperand(v, s)
}

// setCursor: CURSor INSERT|OVERTYPE BLOCK|UNDERLINE|BAR [BLINK|STEADY].
func setCursor(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) < 2 {
        return missingOperand(v)
    }
    if len(w) > 3 {
        return badOperand(v, s)
    }
    var m, shape, blink string
    if abbrev(w[0], "INSERT", 3) {
        m = "INSERT"
    } else if abbrev(w[0], "OVERTYPE", 4) {
        m = "OVERTYPE"
    } else {
        return badOperand(v, w[0])
    }
    if abbrev(w[1], "BLOCK", 5) {
        shape = "BLOCK"
    } else if abbrev(w[1], "UNDERLINE", 5) {
        shape = "UNDERLINE"
    } else if abbrev(w[1], "BAR", 3) {
        shape = "BAR"
    } else {
        return badOperand(v, w[1])
    }
    if len(w) < 3 || abbrev(w[2], "BLINK", 5) {
        blink = "BLINK"
    } else if abbrev(w[2], "STEADY", 6) {
        blink = "STEADY"
    } else {
        return badOperand(v, w[2])
    }
    scrCursorShapes()[m] = [2]string{shape, blink}
    return succeed()
}

// setCmdline: CMDline ON | TOP | BOTTOM | OFF.
func setCmdline(v *View, s string) (string, bool) {
    s = trimBoth(s)
    a := upper(s)
    switch {
    case abbrev(a, "ON", 1):
        v.cmdline = "ON"
    case abbrev(a, "OFF", 2):
        v.cmdline = "OFF"
    case abbrev(a, "TOP", 1):
        v.cmdline = "TOP"
    case abbrev(a, "BOTTOM", 1):
        v.cmdline = "BOTTOM"
    default:
        return badOperand(v, s)
    }
    if v.cmdline != "OFF" {
        v.cursor = fieldCursor(fid(fkCmd), 1)
    }
    return succeed()
}

// setTrailing: TRAILing ON|OFF|REMOVE|SINGLE|EMPTY.
func setTrailing(v *View, s string) (string, bool) {
    s = trimBoth(s)
    a := upper(s)
    switch {
    case abbrev(a, "ON", 2):
        v.fd.trailing = "ON"
    case abbrev(a, "OFF", 2):
        v.fd.trailing = "OFF"
    case abbrev(a, "REMOVE", 1):
        v.fd.trailing = "REMOVE"
    case abbrev(a, "SINGLE", 1):
        v.fd.trailing = "SINGLE"
    case abbrev(a, "EMPTY", 1):
        v.fd.trailing = "EMPTY"
    default:
        return badOperand(v, s)
    }
    return succeed()
}

// setMouse: SET MOUSE ON|OFF | button function|COMMAND text -- the mouse
// used (or not), or what a button or the wheel does.
func setMouse(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    w0 := upper(sc.UptoOrEnd(csBlank))
    if w0 == "" {
        return missingOperand(v)
    }
    if w0 == "ON" || w0 == "OFF" {
        sc.Blanks()
        if !sc.AtEnd() {
            return badOperand(v, sc.TabEnd())
        }
        scrSetMouse(w0 == "ON")
        return succeed()
    }
    canon, ok := mouseKeyCanon(w0, true)
    if !ok {
        return badOperand(v, w0)
    }
    sc.Blanks()
    if sc.AtEnd() {
        return setKey(v, canon)
    }
    rest := sc.TabEnd()
    sr := scan(rest)
    f, _ := sr.Many(csLetters)
    if upper(f) == "KEYDEF" {
        return setKeydef(v, canon+" "+sr.TabEnd())
    }
    return setKey(v, canon+" "+rest)
}

// setTabs: TABs col1 col2 ...
func setTabs(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    var t []int
    last := 0
    for _, x := range w {
        n, ok := number(x)
        if !ok || n <= last {
            return badOperand(v, x)
        }
        if tooFar(v, n) {
            return failed()
        }
        t = append(t, n)
        last = n
    }
    v.tabs = t
    return succeed()
}

// setCtlchar: CTLchar c Escape | c OFF | OFF | c [Protect|Noprotect]
// [color] [exthi] [High|Nohigh|Invisible] [PSx] -- control characters for
// reserved lines, as XEDIT's: the escape character c followed by a
// control character shows what comes after it as that one says (PSx is
// taken, and does nothing).
func setCtlchar(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    if len(w) == 1 && upper(w[0]) == "OFF" {
        v.ctlEsc, v.ctl = "", nil
        return succeed()
    }
    if len(w[0]) != 1 {
        return badOperand(v, w[0])
    }
    c := w[0][0]
    if len(w) == 1 {
        return missingOperand(v)
    }
    if len(w) == 2 {
        switch u := upper(w[1]); {
        case abbrev(u, "ESCAPE", 1):
            v.ctlEsc = w[0]
            return succeed()
        case u == "OFF":
            delete(v.ctl, c)
            if v.ctlEsc == w[0] {
                v.ctlEsc = ""
            }
            return succeed()
        }
    }
    d := &CtlChar{prot: true, c: color("DEFAULT", "NONE", false)}
    var rest []string
    for _, x := range w[1:] {
        switch u := upper(x); {
        case abbrev(u, "PROTECT", 1):
            d.prot = true
        case abbrev(u, "NOPROTECT", 1) && !abbrev(u, "NOHIGH", 3) && !abbrev(u, "NONE", 3):
            d.prot = false
        case abbrev(u, "INVISIBLE", 1):
            d.invisible = true
        default:
            rest = append(rest, x)
        }
    }
    if r := parseColor(rest, d.c, false); len(r) > 0 {
        return badOperand(v, r[0])
    }
    if _, had := v.ctl[c]; !had && len(v.ctl) >= 63 {
        return emsg(v, "Cannot define more than 63 CTLCHARs")
    }
    if v.ctl == nil {
        v.ctl = map[byte]*CtlChar{}
    }
    v.ctl[c] = d
    return succeed()
}

// setLinejoin: LINEJoin ON|OFF -- in the text, Enter with insert mode on
// splits the line at the cursor, Del at or past the end of a line joins
// the next one, Backspace in its first column joins it to the line above
// (OFF, the default: XEDIT's -- Enter goes to the next line, and Del and
// Backspace stop at the ends of the line).  The file's, as INDENT is.
func setLinejoin(v *View, s string) (string, bool) { return setOnoff(v, s, &v.fd.lineJoin, 0) }

// setIndent: INDent n|AUTO|OFF -- the size of an indentation level, for
// the tab keys (TABKEY, SOS TABF and TABB go level by level) and
// AUTOINDENT; AUTO guesses it from the file; OFF (the default): the tab
// keys go by the TABS columns.  The file's, as TABSIN is.
func setIndent(v *View, s string) (string, bool) {
    a := upper(trimBoth(s))
    switch {
    case a == "":
        return missingOperand(v)
    case a == "OFF":
        v.fd.indent = 0
    case abbrev(a, "AUTO", 1):
        v.fd.indent = -1
    default:
        n, ok := number(a)
        if !ok || n <= 0 {
            return badOperand(v, s)
        }
        if tooFar(v, n) {
            return failed()
        }
        v.fd.indent = n
    }
    return succeed()
}

// setTabsin: TABSIn ON|OFF [n].
func setTabsin(v *View, s string) (string, bool) {
    w := wordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return badOperand(v, s)
    }
    on, ok := onoff(w[0])
    if !ok {
        return badOperand(v, s)
    }
    n := 8
    if v.fd.tabsin != 0 {
        n = v.fd.tabsin
    }
    if len(w) == 2 {
        k, ok := number(w[1])
        if !ok || k <= 0 {
            return badOperand(v, w[1])
        }
        if tooFar(v, k) {
            return failed()
        }
        n = k
    }
    if on && v.fd.tabsin == 0 {
        for _, l := range v.fd.lines {
            if strings.Contains(l.text, TAB_FILL) {
                return emsg(v, "TABSIN ON is not possible: the file has byte FF")
            }
        }
    }
    // (the fillers of the old setting taken out, the new one's put in:
    // with TABSIN OFF byte FF is a character, not to be taken out)
    old := v.fd.tabsin
    if on {
        v.fd.tabsin = n
    } else {
        v.fd.tabsin = 0
    }
    for l := 1; l <= v.nl(); l++ {
        t := v.lt(l)
        if old != 0 {
            t = tabCompress(t)
        }
        v.ln(l).text = tabExpand(v, t)
        lineChanged(v, l)
    }
    if v.codec != nil {
        v.codec.ff = v.fd.tabsin == 0
    }
    return succeed()
}

func setTabdisplay(v *View, s string) (string, bool) { return setOnoff(v, s, &v.tabdisplay, 0) }

// setTrunc: TRunc n|*.
func setTrunc(v *View, s string) (string, bool) {
    s = trimBoth(s)
    if s == "*" {
        v.trunc = 0
        return succeed()
    }
    n, ok := number(s)
    if !ok || n <= 0 {
        return badOperand(v, s)
    }
    if tooFar(v, n) {
        return failed()
    }
    v.trunc = n
    return succeed()
}

// setLastlorc: SET LASTLORC [line].
func setLastlorc(v *View, s string) (string, bool) {
    v.lastlorc = trimLeft(s)
    return succeed()
}

// setSpill: SPILL OFF|ON|WORD.
func setSpill(v *View, s string) (string, bool) {
    switch upper(trimBoth(s)) {
    case "OFF":
        v.spill = ""
    case "ON":
        v.spill = "ON"
    case "WORD":
        v.spill = "WORD"
    default:
        return badOperand(v, s)
    }
    return succeed()
}

// parseColor parses color operands from the front of w into c,
// stopping at the first word that is not one; returns what is left.
func parseColor(w []string, c *Color, nonum bool) []string {
    for len(w) > 0 {
        a := upper(w[0])
        if n, ok := colorName(a, nonum); ok {
            c.name = n
        } else if a == "ON" && len(w) > 1 {
            if n, ok := colorName(upper(w[1]), nonum); ok {
                w = w[1:]
                if n == "DEFAULT" {
                    c.bg = ""
                } else {
                    c.bg = n
                }
            } else {
                break
            }
        } else if abbrev(a, "REVVIDEO", 3) {
            c.ext = "REVVIDEO"
        } else if abbrev(a, "BLINK", 3) {
            c.ext = "BLINK"
        } else if abbrev(a, "UNDERLINE", 1) {
            c.ext = "UNDERLINE"
        } else if abbrev(a, "NONE", 3) {
            c.ext = "NONE"
        } else if abbrev(a, "HIGH", 1) || a == "BRIGHT" || a == "BOLD" {
            c.high = true
        } else if abbrev(a, "NOHIGH", 3) || a == "NOBRIGHT" || a == "NOBOLD" {
            c.high = false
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
    if !nonum && a != "" && allIn(csDigits, a) {
        if n, ok := number(a); ok && n <= 255 {
            return itoa(n), true
        }
    }
    if strings.HasPrefix(a, "RGB:") {
        h := a[4:]
        if len(h) == 6 && allIn(csDigits.Union(cs("ABCDEF")), h) {
            return a, true
        }
    }
    return "", false
}

// setColor: COLOR area|* [color] [exthi] [High|NOHigh] [PSn].
func setColor(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) < 2 {
        return missingOperand(v)
    }
    a := upper(w[0])
    w = w[1:]
    var areas []string
    if a == "*" {
        for _, x := range colorAreas {
            areas = append(areas, x.name)
        }
    } else {
        found := false
        for _, x := range colorAreas {
            if len(a) >= x.min && len(a) <= len(x.name) && x.name[:len(a)] == a {
                areas = append(areas, x.name)
                found = true
                break
            }
        }
        if !found {
            return badOperand(v, a)
        }
    }
    // (checked first: a color with a bad word in it changes nothing)
    if rest := parseColor(w, &Color{}, false); len(rest) > 0 {
        return badOperand(v, rest[0])
    }
    for _, area := range areas {
        var c *Color
        if colorsOf(v)[area] != nil {
            c = colorsOf(v)[area].copy()
        } else {
            c = color("DEFAULT", "NONE", false)
        }
        parseColor(w, c, false)
        colorsOf(v)[area] = c
    }
    return succeed()
}

// setSyncolor: SYNCOLor class|* [color] [ON color] [exthi] [High|NOHigh].
func setSyncolor(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) < 2 {
        return missingOperand(v)
    }
    a := upper(w[0])
    w = w[1:]
    var names []string
    if a == "*" {
        // (each class once: it may have a color set and a grammar's)
        for k := range syncolors {
            names = append(names, k)
        }
        for k := range synDefcolors {
            if syncolors[k] == nil {
                names = append(names, k)
            }
        }
        sort.Strings(names)
    } else {
        names = []string{a}
    }
    if len(w) == 1 && upper(w[0]) == "OFF" {
        for _, n := range names {
            delete(syncolors, n)
        }
        return succeed()
    }
    // (checked first: a color with a bad word in it changes nothing)
    if rest := parseColor(w, &Color{}, false); len(rest) > 0 {
        return badOperand(v, rest[0])
    }
    for _, n := range names {
        var c *Color
        if syncolors[n] != nil {
            c = syncolors[n].copy()
        } else if synDefcolors[n] != nil {
            c = synDefcolors[n].copy()
        } else {
            c = color("DEFAULT", "NONE", false)
        }
        parseColor(w, c, false)
        syncolors[n] = c
    }
    return succeed()
}

// setReserved: RESERVED M[+n|-n]|n [color...] text | ... OFF.
func setReserved(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    spec := upper(sc.UptoOrEnd(csBlank))
    sc.Blanks()
    text := sc.TabEnd()
    if spec == "" {
        return missingOperand(v)
    }
    if _, ok := specRow(spec, 24); !ok {
        return badOperand(v, spec)
    }
    if upper(trim(text)) == "OFF" {
        delete(v.reserved, spec)
        return succeed()
    }
    c := color("DEFAULT", "NONE", false)
    w := wordList(text)
    n := len(w)
    w = parseColor(w, c, true)
    for i := 0; i < n-len(w); i++ {
        t := scan(text)
        t.Blanks()
        t.UptoOrEnd(csBlank)
        t.Blanks()
        text = t.TabEnd()
    }
    v.reserved[spec] = Reserved{c, text}
    return succeed()
}

// setSynonym: SYNonym ON|OFF | SYNonym [LINEND char] newname [n] definition.
func setSynonym(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    a, _ := sc.Many(csLetters)
    a = upper(a)
    if sc.AtEnd() && (a == "ON" || a == "OFF") {
        v.synonymOff = a == "OFF"
        return succeed()
    }
    lchar := ""
    // (LINEND as a word on its own: a synonym LINEND2 is a name)
    if abbrev(a, "LINEND", 5) && !sc.AtEnd() && sc.Peek() == ' ' {
        sc.Blanks()
        c, ok := sc.Move(1)
        if !ok {
            return missingOperand(v)
        }
        lchar = c
        sc.Blanks()
        a = upper(sc.UptoOrEnd(csBlank))
    } else {
        a += upper(sc.UptoOrEnd(csBlank))
    }
    name := a
    sc.Blanks()
    p := sc.Pos
    d, hasD := sc.Many(csDigits)
    n, hasN := 0, false
    if hasD && !sc.AtEnd() && sc.Peek() == ' ' {
        sc.Blanks()
        if !sc.AtEnd() {
            if k, ok := number(d); ok {
                n, hasN = k, true
            }
        } else {
            sc.Pos = p
        }
    } else {
        sc.Pos = p
    }
    sc.Blanks()
    def := trim(sc.TabEnd())
    if name == "" {
        return missingOperand(v)
    }
    name = strings.ToUpper(toUTF8(v, name))
    if def == "" {
        removeSynonym(name)
        return succeed()
    }
    nrunes := utf8.RuneCountInString(name)
    min := nrunes
    if hasN && n == 0 {
        return badOperand(v, "0") // (an abbreviation of no letters)
    }
    if hasN {
        // (longer than the name: refused)
        if n > nrunes {
            return emsg(v, "Synonym abbreviation too large")
        }
        min = n
    }
    putSynonym(&Synonym{name, min, toUTF8(v, def), toUTF8(v, lchar)})
    return succeed()
}

// setBackup: BACKup ON [suffix] | OFF.
func setBackup(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) > 0 {
        switch upper(w[0]) {
        case "OFF":
            if len(w) == 1 {
                v.fd.backup = ""
                return succeed()
            }
        case "ON":
            if len(w) <= 2 {
                if len(w) == 2 {
                    v.fd.backup = w[1]
                } else {
                    v.fd.backup = ".bak"
                }
                return succeed()
            }
        }
    }
    return badOperand(v, s)
}

func setTimecheck(v *View, s string) (string, bool) { return setOnoff(v, s, &v.fd.timecheck, 0) }

// setRange: RANge target1 target2.
func setRange(v *View, s string) (string, bool) {
    if trim(s) == "" {
        v.rangeLo, v.rangeHi = 0, 0
        return succeed()
    }
    t1, t2, ok := twoTargets(v, s)
    if !ok {
        return failed()
    }
    saveLo, saveHi := v.rangeLo, v.rangeHi
    v.rangeLo, v.rangeHi = 0, 0
    r1 := findTarget(v, t1)
    r2 := findTarget(v, t2)
    if r1.rc == 2 || r2.rc == 2 {
        v.rangeLo, v.rangeHi = saveLo, saveHi
        return emsg(v, "Target not found")
    }
    lo := imax(1, imin(r1.line, r2.line))
    hi := imin(v.nl(), imax(r1.line, r2.line))
    if lo > hi {
        v.rangeLo, v.rangeHi = saveLo, saveHi
        return emsg(v, "No lines in range")
    }
    if lo == 1 && hi == v.nl() {
        return succeed()
    }
    v.rangeLo = lo
    v.rangeHi = hi
    if !(tofl(v) <= v.cur && v.cur <= eofl(v)) {
        v.cur = tofl(v)
    }
    return succeed()
}

func setVarblank(v *View, s string) (string, bool) { return setOnoff(v, s, &v.varblank, 0) }

// setSpan: SPAN ON|OFF [Blank|Noblank [n|*]].
func setSpan(v *View, s string) (string, bool) {
    w := wordList(s)
    if !(1 <= len(w) && len(w) <= 3) {
        return badOperand(v, s)
    }
    state, ok := onoff(w[0])
    if !ok {
        return badOperand(v, s)
    }
    blank := v.spanBlank
    n := v.spanN
    if len(w) >= 2 {
        b := upper(w[1])
        if abbrev(b, "BLANK", 1) {
            blank = true
        } else if abbrev(b, "NOBLANK", 1) {
            blank = false
        } else {
            return badOperand(v, w[1])
        }
    }
    if len(w) >= 3 {
        if w[2] == "*" {
            n = 0
        } else {
            k, ok := number(w[2])
            if !ok || k <= 1 {
                return badOperand(v, w[2])
            }
            n = k
        }
    }
    v.spanOn = state
    v.spanBlank = blank
    v.spanN = n
    return succeed()
}

func setStay(v *View, s string) (string, bool) { return setOnoff(v, s, &v.stay, 0) }

// setArbchar: ARBchar ON|OFF [char] or ARBchar char.
func setArbchar(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 || len(w) > 2 {
        return badOperand(v, s)
    }
    if state, ok := onoff(w[0]); ok {
        if len(w) == 2 {
            if len(w[1]) != 1 {
                return badOperand(v, w[1])
            }
            v.arbChar = w[1]
        }
        v.arbOn = state
        return succeed()
    }
    if len(w) == 1 && len(w[0]) == 1 {
        v.arbChar = w[0]
        return succeed()
    }
    return badOperand(v, s)
}

// setCase: CASE Mixed|Uppercase [Respect|Ignore].
func setCase(v *View, s string) (string, bool) {
    w := wordList(s)
    if !(1 <= len(w) && len(w) <= 2) {
        return badOperand(v, s)
    }
    a := upper(w[0])
    if abbrev(a, "MIXED", 1) {
        v.caseUpper = false
    } else if abbrev(a, "UPPERCASE", 1) {
        v.caseUpper = true
    } else {
        return badOperand(v, w[0])
    }
    if len(w) > 1 {
        b := upper(w[1])
        if abbrev(b, "RESPECT", 1) {
            v.caseIgnore = false
        } else if abbrev(b, "IGNORE", 1) {
            v.caseIgnore = true
        } else {
            return badOperand(v, w[1])
        }
    }
    return succeed()
}

// setZone: ZONE first last|*.
func setZone(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) != 2 {
        return badOperand(v, s)
    }
    l, ok := number(w[0])
    if !ok {
        return badOperand(v, w[0])
    }
    r := 0
    if w[1] != "*" {
        r, ok = number(w[1])
        if !ok {
            return badOperand(v, w[1])
        }
        if r < l {
            return badOperand(v, s)
        }
    }
    if l < 1 {
        return badOperand(v, s)
    }
    if tooFar(v, l) || tooFar(v, r) {
        return failed()
    }
    v.zoneL = l
    v.zoneR = r
    return succeed()
}

// setPoint: POINT .name [OFF].
func setPoint(v *View, s string) (string, bool) {
    w := wordList(s)
    if !(1 <= len(w) && len(w) <= 2) || w[0][0] != '.' || len(w[0]) < 2 {
        return badOperand(v, s)
    }
    name := upper(w[0][1:])
    if hasAny(csLetters.Union(csDigits).Not(), name) {
        return emsg(v, "Invalid line name: "+w[0])
    }
    if len(w) == 2 {
        if upper(w[1]) != "OFF" {
            return badOperand(v, w[1])
        }
        if _, ok := v.points[name]; !ok {
            return emsg(v, "Named line not found: "+w[0])
        }
        delete(v.points, name)
        return succeed()
    }
    v.points[name] = v.cur
    return succeed()
}

// firstRaw is the first line of v's file as on disk, and whether there
// is one.
func firstRaw(v *View) (string, bool) {
    if v.nl() == 0 {
        return "", false
    }
    return rawText(v, v.lt(1)), true
}

// setSyntax: SYNTax OFF | AUTO | name | RELOAD.
func setSyntax(v *View, s string) (string, bool) {
    a := upper(trimBoth(s))
    if a == "" {
        return missingOperand(v)
    }
    if a == "RELOAD" {
        syntaxInit()
        for _, m := range synErrors {
            msg(v, m)
        }
        done := map[*FData]bool{}
        vs := ring
        if vs == nil {
            vs = []*View{v}
        }
        for _, w := range vs {
            if done[w.fd] {
                continue
            }
            done[w.fd] = true
            name := ""
            if w.fd.syntax != nil {
                name = w.fd.syntax.name
            }
            var syn *Syntax
            if w.fd.synAuto {
                f, has := firstRaw(w)
                syn = syntaxFor(w.fname, f, has)
            } else if name != "" {
                syn = syntaxNamed(name)
            }
            syntaxUse(w, syn)
        }
        msg(v, itoa(len(syntaxes))+" syntax(es) loaded")
        return succeed()
    }
    if a == "OFF" {
        v.fd.synAuto = false
        syntaxUse(v, nil)
        return succeed()
    }
    if a == "AUTO" {
        v.fd.synAuto = true
        f, has := firstRaw(v)
        syntaxUse(v, syntaxFor(v.fname, f, has))
        return succeed()
    }
    syn := syntaxNamed(a)
    if syn == nil {
        return badOperand(v, s)
    }
    v.fd.synAuto = false
    syntaxUse(v, syn)
    return succeed()
}

// fKey: is option opt, with rest after it, a function key named as a PC
// keyboard has it -- F1 to F24, for PF1 to PF24 (F13 to F24 are
// Shift-F1 to Shift-F12)?
// fName is how IEDIT shows function key aid a: F5 for PF5 (XEDIT's
// name, which a macro's READ still gives); another key as it is.
func fName(a string) string {
    if d, ok := strings.CutPrefix(a, "PF"); ok && d != "" && allIn(csDigits, d) {
        return "F" + d
    }
    return a
}

func fKey(opt, rest string) bool {
    return upper(opt) == "F" && rest != "" && rest[0] >= '1' && rest[0] <= '9'
}
