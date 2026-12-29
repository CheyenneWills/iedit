// The key maps: the one in force for a view, and what keys do
// by default.

package screen

import (
    "iedit/internal/editor"
    "iedit/internal/utils"
)

// BaseKeys is what the keys do to begin with: each file gets a copy.
var BaseKeys *editor.KeyMap

// KeymapOf is what the keys do in view v's file (the initial keys for no
// view): each file has its own, as it has its PF keys.
func KeymapOf(v *editor.View) *editor.KeyMap {
    if BaseKeys == nil {
        ScrKeysInit()
    }
    if v == nil {
        return BaseKeys
    }
    if v.Fd.Keys == nil {
        v.Fd.Keys = BaseKeys.Copy()
    }
    return v.Fd.Keys
}

// UseKeys makes the screen read keys with km: the file's the cursor is
// in.
func UseKeys(km *editor.KeyMap) {
    editor.Scr.Aidkeys, editor.Scr.Keyfunc, editor.Scr.Keycmd, editor.Scr.Keysep, editor.Scr.Keymode = km.Aid, km.Fn, km.Cmd, km.Sep, km.Mode
}

// scrKeyGiven: has key k been given something here -- an attention, a
// function or a command (or the start of a chord)?
func scrKeyGiven(k string) bool {
    _, a := editor.Scr.Aidkeys[k]
    _, f := editor.Scr.Keyfunc[k]
    _, c := editor.Scr.Keycmd[k]
    return a || f || c || KeyChordStarts(scrKeys(), k) || keyResolve(k) != k
}

// scrKeys is the keys the screen reads with now.
func scrKeys() *editor.KeyMap {
    return &editor.KeyMap{Aid: editor.Scr.Aidkeys, Fn: editor.Scr.Keyfunc, Cmd: editor.Scr.Keycmd, Sep: editor.Scr.Keysep, Mode: editor.Scr.Keymode}
}

// ScrKeysInit: the keys as they are to begin with.
func ScrKeysInit() {
    editor.Scr.Aidkeys = map[string]string{}
    editor.Scr.Aidkeys["ENTER"] = "ENTER"
    for i := 1; i <= 12; i++ {
        editor.Scr.Aidkeys["F"+utils.Itoa(i)] = "PF" + utils.Itoa(i)
        editor.Scr.Aidkeys["S-F"+utils.Itoa(i)] = "PF" + utils.Itoa(i+12)
    }
    for i := 1; i <= 3; i++ {
        editor.Scr.Aidkeys["A-"+utils.Itoa(i)] = "PA" + utils.Itoa(i)
    }
    editor.Scr.Aidkeys["C-L"] = "CLEAR"
    editor.Scr.Aidkeys["PGUP"] = "PGUP"
    editor.Scr.Aidkeys["PGDN"] = "PGDN"
    editor.Scr.Aidkeys["RESIZE"] = "RESIZE"
    editor.Scr.Aidkeys["LSP"] = "LSP"
    editor.Scr.Aidkeys["A-ENTER"] = "ENTER"
    editor.Scr.Keyfunc = map[string]string{}
    // (Enter in the text: the next line; elsewhere it is ENTER)
    editor.Scr.Keyfunc["FILEAREA:ENTER"] = "RETURN"
    editor.Scr.Keyfunc["TAB"] = "FIELDNEXT"
    editor.Scr.Keyfunc["BTAB"] = "FIELDPREV"
    editor.Scr.Keyfunc["C-TAB"] = "TABCHAR"
    editor.Scr.Keyfunc["A-TAB"] = "TABCHAR"

    editor.Scr.Keycmd = map[string]string{}
    editor.Scr.Keysep = map[string]string{}
    editor.Scr.Keymode = map[string]string{}
    editor.Scr.Keycmd["C-C"] = "CLIPBOARD COPY"
    editor.Scr.Keycmd["C-X"] = "CLIPBOARD CUT"
    editor.Scr.Keycmd["C-V"] = "CLIPBOARD PASTE"
    editor.Scr.Keyfunc["C-Z"] = "UNDO"
    editor.Scr.Keycmd["C-Y"] = "REDO"
    editor.Scr.Keycmd["C-SPACE"] = "LSP COMPLETE"
    editor.Scr.Keycmd["C-]"] = "CMATCH"
    // (Tab and Shift-Tab in the text: the tab stops -- SET INDENT's
    // levels, else the TABS columns; elsewhere the next or previous field)
    editor.Scr.Keycmd["FILEAREA:TAB"] = "SOS TABF"
    editor.Scr.Keycmd["FILEAREA:BTAB"] = "SOS TABB"
    editor.Scr.Keycmd["A-S"] = "LSP SIGNATURE"
    BaseKeys = scrKeys()
}

// KeyBuiltin is what a key does with no function or command given it
// (SET KEY name alone): the same functions SET KEY can give any key.
var KeyBuiltin = map[string]string{
    "UP": "CURSORUP", "DOWN": "CURSORDOWN", "LEFT": "CURSORLEFT", "RIGHT": "CURSORRIGHT",
    "HOME": "HOME", "END": "END", "INS": "INSERTTOGGLE", "DEL": "DELCHAR",
    "BS": "BACKSPACE", "C-E": "ERASEEOF", "C-K": "ERASEEOF",
}

// KeyFunction is the function key k does: the one SET KEY gave it, else
// its own (keyBuiltin), else "".
func KeyFunction(k string) string {
    if f, ok := editor.Scr.Keyfunc[k]; ok {
        return f
    }
    return KeyBuiltin[k]
}

// IsPa1Key: does key k currently act as PA1 (without a SET KEY command or
// function override)?
func IsPa1Key(k string) bool {
    if _, ok := editor.Scr.Keycmd[k]; ok {
        return false
    }
    if KeyFunction(k) != "" {
        return false
    }
    return editor.Scr.Aidkeys[k] == "PA1"
}

// SetMouse turns mouse reporting on or off.
func SetMouse(on bool) {
    editor.Scr.Mouse = on
    if editor.Scr.Stty != "" {
        if on {
            Writes("\x1b[?1000h\x1b[?1002h\x1b[?1006h")
        } else {
            Writes("\x1b[?1006l\x1b[?1002l\x1b[?1000l")
        }
        Flush()
    }
}
