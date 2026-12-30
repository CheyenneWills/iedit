// Reading the screen until an attention key, and what each key does.

package screen

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// Read lets the user edit the screen until an attention key is
// pressed, then returns an Aid.
func Read() *editor.Aid {
    var a string
    for {
        if editor.Scr.CursorHook != nil {
            editor.Scr.CursorHook()
        }
        Paint()
        // (the keys of the file the cursor is in)
        UseKeys(KeymapOf(viewAtCursor()))
        Kbd.idle = editor.Scr.Idle
        scrKeyPos = nil
        k := Readkey()
        Kbd.idle = nil
        // (a message over the command line goes at the next key, typed or
        // an attention -- QUERY LASTMSG says it again)
        if k != "RESIZE" && k != "LSP" {
            scrUncover()
        }
        // (a modified key -- C-UP, S-HOME -- that is not given anything
        // is the key without them)
        if editor.Scr.Chord == "" && KeyPlain(k) != k && !scrKeyGiven(k) {
            k = KeyPlain(k)
        }
        if k == "MOUSE" {
            mapped, aid := MouseEvent()
            if aid != "" {
                if editor.Scr.Chord != "" {
                    p := editor.Scr.Chord
                    editor.Scr.Chord = ""
                    a = "CHORDX:" + p + "," + aid
                    break
                }
                a = aid
                break
            }
            if mapped == "" {
                continue
            }
            k = mapped
        }
        // keys in chords (SET KEY A-S,A-1 ...): the first waits for the
        // next, the editor showing that it does (CHORD:), and so on while
        // the keys so far start a longer chord; Esc forgets them, and
        // keys that are not given anything are said to be so (CHORDX:)
        if p := editor.Scr.Chord; p != "" && k != "RESIZE" && k != "LSP" {
            editor.Scr.Chord = ""
            if k == "ESC" {
                a = "CHORDX:"
                break
            }
            k = p + "," + k
            if KeyChordStarts(scrKeys(), k) {
                a = "CHORD:" + k
                break
            }
            _, f := editor.Scr.Keyfunc[k]
            _, c := editor.Scr.Keycmd[k]
            if !f && !c {
                a = "CHORDX:" + k
                break
            }
        } else {
            // (what the key is given where it is pressed: CMDLINE:A-UP)
            k = keyResolve(k)
            if KeyChordStarts(scrKeys(), k) {
                a = "CHORD:" + k
                break
            }
        }
        if a = scrKey(k); a != "" {
            break
        }
    }

    return scrAid(a)
}

// scrAid is the attention for key a: where the cursor is (its field, and
// its place in it) and the fields changed on the screen (none for CLEAR
// and the PA keys, which send nothing typed).
func scrAid(a string) *editor.Aid {
    if a == "RESIZE" {
        Getsize()
    }
    var changed []*editor.Field
    if !(a == "CLEAR" || a == "PA1" || a == "PA2" || a == "PA3") {
        for _, f := range editor.Scr.Fields {
            if f.Mdt {
                changed = append(changed, f)
            }
        }
    }
    var fo *editor.Field
    off := 0
    if f, o, ok := scrInputField(); ok {
        fo, off = f, o
    } else if i := Curfield(); i > 0 {
        fo = editor.Scr.Fields[i-1]
        off = editor.Scr.Ccol - fo.Col + 1
    }
    editor.Scr.LastArea = scrCursorArea()
    if fo != nil {
        return &editor.Aid{Key: a, Row: editor.Scr.Crow, Col: editor.Scr.Ccol, Fld: fo, Off: off + fo.Hs, Changed: changed}
    }
    return &editor.Aid{Key: a, Row: editor.Scr.Crow, Col: editor.Scr.Ccol, Fld: nil, Off: 0, Changed: changed}
}

// scrKey handles key k (resolved: a chord, a context, a mouse event's
// key), the attention key that ends the read, "" to read on.
func scrKey(k string) string {
    if a, ok := scrFuncKey(k); ok {
        return a
    }
    if k == "PASTE" {
        return scrPasteKey()
    }
    if c, ok := editor.Scr.Keycmd[k]; ok {
        if r, local := scrLocalKey(c, "KEY:"+k); local {
            return r
        }
        return "KEY:" + k
    }
    if fn := KeyFunction(k); fn != "" {
        return scrEditKey(fn)
    }
    if r, ok := editor.Scr.Aidkeys[k]; ok {
        return scrAidKey(r)
    }
    return scrOtherKey(k)
}

// scrFuncKey handles key k if it is given one of the functions that
// move between fields or areas, type a tab, take back typing, or (in the
// text) end the line: the attention key that ends the read ("" to read
// on), and whether k was one of them.
func scrFuncKey(k string) (string, bool) {
    switch editor.Scr.Keyfunc[k] {
    case "TABCHAR":
        u := scrUndoBegin("")
        if r, _ := scrTabchar(); r == "TABEXPAND" {
            return "TABEXPAND", true
        }
        scrUndoEnd(u)
        return "", true
    case "AREANEXT":
        scrAreaJump(1)
        return "", true
    case "AREAPREV":
        scrAreaJump(-1)
        return "", true
    case "FIELDNEXT":
        // (on the command line after a command that takes a file
        // name: complete it instead)
        if f, o, ok := scrInputField(); ok && f.Id.Kind == editor.FkCmd && f.Scroll &&
            editor.Scr.CompleteHook != nil && editor.Scr.CompleteHook(f.Val, f.Hs+o) {
            return "COMPLETE", true
        }
        scrTab()
        return "", true
    case "FIELDPREV":
        scrBacktab()
        return "", true
    case "UNDO":
        if scrUndoStep() {
            return "", true
        }
        return "UNDO", true
    case "RETURN":
        if scrInText() {
            // (SET ENTER IGNORE: nothing in the file area)
            if d := editor.KeysOf(viewAtCursor())["ENTER"]; KeyBare(k) == "ENTER" && d != nil && d.Mode == "IGNORE" && d.Str == "" {
                return "ENTERIGNORE", true
            }
            if r := scrReturn(); r != "" {
                return r, true
            }
            return "", true
        }
        return scrAidKey("ENTER"), true
    }
    return "", false
}

// scrPasteKey handles a bracketed paste (kbd.paste): files dropped on the
// terminal (opened, asked first in the text), else text typed in as if
// at the keyboard where it can be, else PASTE for the editor.
func scrPasteKey() string {
    if !editor.MacroInRead {
        if specs, ok := DropFiles(Kbd.paste); ok && len(specs) > 0 {
            f, _, inField := scrInputField()
            doOpen := false
            switch {
            case inField && (f.Id.Kind == editor.FkData || f.Id.Kind == editor.FkInput || f.Id.Kind == editor.FkHex):
                switch scrDropPrompt(specs) {
                case "OPEN":
                    doOpen = true
                case "CANCEL":
                    return ""
                }
            case inField && f.Id.Kind == editor.FkCmd && utils.Trim(f.Val) != "":
                // (onto a command line with something on it: the
                // names typed in at the cursor, inserted or over
                // what is there as insert mode says -- GET <drop>;
                // names a line each are put a blank apart)
                Kbd.paste = strings.TrimSpace(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(Kbd.paste))
            default:
                doOpen = true
            }
            if doOpen {
                editor.Scr.Drop = specs
                return "DROP"
            }
        }
    }
    if !utils.HasAny(scrPlain.Not(), Kbd.paste) {
        if _, _, ok := scrInputField(); ok {
            u := scrUndoBegin("")
            for i := 0; i < len(Kbd.paste); i++ {
                if r, _ := scrType(Kbd.paste[i : i+1]); r == "SCROLLRIGHT" {
                    for j := i + 1; j < len(Kbd.paste); j++ {
                        Kbd.Typeahead = append(Kbd.Typeahead, Kbd.paste[j:j+1])
                    }
                    scrUndoEnd(u)
                    return "SCROLLRIGHT"
                }
            }
            scrUndoEnd(u)
            return ""
        }
    }
    editor.Scr.Paste = Kbd.paste
    return "PASTE"
}

// scrEditKey handles a key given function fn: the cursor keys, Home and
// End, insert mode, Del, Backspace and Ctrl-E -- an attention key when
// one of them ends the read ("" to read on).
func scrEditKey(fn string) string {
    if fn == "NONE" {
        return ""
    }
    if r := scrEdge(fn); r != "" {
        return r
    }
    switch fn {
    case "CURSORUP":
        scrMove(-1, 0)
    case "CURSORDOWN":
        scrMove(1, 0)
    case "CURSORLEFT":
        scrMove(0, -1)
    case "CURSORRIGHT":
        scrMove(0, 1)
    case "HOME":
        if scrFieldHome() == "HOMELINE" {
            return "HOMELINE"
        }
    case "END":
        if FieldEnd() == "ENDLINE" {
            return "ENDLINE"
        }
    case "INSERTTOGGLE":
        editor.Scr.Insert = !editor.Scr.Insert
        curposShow() // (its ^)
    case "DELCHAR":
        // (at or past the end of a line's text: the next line
        // joined there, once what was typed is in the file)
        if scrJoinNext() {
            return "JOINNEXT"
        }
        u := scrUndoBegin("")
        scrDelete()
        scrUndoEnd(u)
    case "BACKSPACE":
        // (in the first column of a line: joined to the one above)
        if scrJoinPrev() {
            return "JOINPREV"
        }
        u := scrUndoBegin("")
        scrBackspace()
        scrUndoEnd(u)
    case "ERASEEOF":
        u := scrUndoBegin("")
        scrEraseEOF()
        scrUndoEnd(u)
    }
    return ""
}

// scrAidKey is what attention key r (ENTER, PF5 ...) does where the
// cursor is: TABKEY, NULLKEY or COPYKEY there (the file's setting) are
// done here ("" to read on); else r ends the read.
func scrAidKey(r string) string {
    if x, local := scrLocalKey(editor.LocalPf(viewAtCursor(), r), r); local {
        return x
    }
    return r
}

// scrLocalKey does key definition d here if it is TABKEY, NULLKEY or
// COPYKEY (and whether it was): what ends the read, "" to read on.
func scrLocalKey(d, r string) (string, bool) {
    switch d {
    case "TABKEY":
        if scrTabkey() {
            return "TABPUSH", true
        }
        return "", true
    case "NULLKEY":
        return "", true
    case "COPYKEY":
        Beep()
        return "", true
    }
    return r, false
}

// scrOtherKey handles any other key: Esc (on the command line, clear it;
// in the text or prefix area, RESET ALL), an unknown key, or a character
// typed -- an attention key when it ends the read ("" to read on).
func scrOtherKey(k string) string {
    // (ESC or an unknown or typed character)
    switch {
    case k == "ESC": // (fixed)
        // on the command line: clear it (a step Ctrl-Z takes back);
        // in the file area: RESET ALL
        if f, _, ok := scrInputField(); ok && f.Id.Kind == editor.FkCmd && f.Scroll {
            if f.Val != "" {
                u := scrUndoBegin("")
                f.Val = ""
                f.Mdt = true
                scrScrollTo(f, 1)
                scrUndoEnd(u)
            }
        } else if h := scrCursorArea(); h != nil && (h.Area == "TEXT" || h.Area == "PREFIX") {
            return "RESETALL"
        }
    case k == "UNKNOWN":
        Beep()
    default:
        if len(k) > 1 && k[0] >= 0xC2 {
            // (in the character set of the file the field shows: on
            // another logical screen, another file's)
            cc := editor.Scr.Codec
            if i := Curfield(); i > 0 && editor.Scr.Fields[i-1].Cs != nil {
                cc = editor.Scr.Fields[i-1].Cs
            }
            if cc == nil {
                Beep()
                return ""
            }
            c, ok := editor.CodecInput(cc, k)
            if !ok {
                Beep()
                return ""
            }
            k = c
        } else if len(k) == 1 && k[0] >= 128 {
            Beep()
            return ""
        }
        if len(k) == 1 {
            u := scrUndoBegin("type")
            if r, _ := scrType(k); r == "SCROLLRIGHT" {
                return "SCROLLRIGHT"
            }
            scrUndoEnd(u)
        } else {
            Beep()
        }
    }
    return ""
}
