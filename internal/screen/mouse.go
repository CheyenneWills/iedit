// The mouse: clicks, drags and the wheel.

package screen

import "iedit/internal/editor"

// mouseKeyBound: is mouse key k given a function or command where the
// pointer is (so the editor acts on it rather than its own mouse
// handling)?
func mouseKeyBound(k string) bool {
    if k == "" {
        return false
    }
    // (a chord going on: the button its next key, given something or not;
    // one that starts a chord)
    if editor.Scr.Chord != "" {
        return true
    }
    // (given something where the pointer is)
    k = keyResolve(k)
    if KeyChordStarts(scrKeys(), k) {
        return true
    }
    if _, ok := editor.Scr.Keycmd[k]; ok {
        return true
    }
    if _, ok := editor.Scr.Keyfunc[k]; ok {
        return true
    }
    if _, ok := editor.Scr.Aidkeys[k]; ok {
        return true
    }
    return false
}

// scrClickCursor puts the cursor where a mouse button given something was
// clicked: in a field to type in, or anywhere in a context (a reserved
// line, the ID line ...), so that what it runs can tell where (EXTRACT
// /CURSOR/).
func scrClickCursor(r, c int) {
    if scrInputAt(r, c, "", 0) || scrContextAt(r, c) != "" {
        editor.Scr.Crow, editor.Scr.Ccol = r, c
    }
}

// useKeysAt takes the keys of the screen at row r, column c (SET
// SCREEN's views may each have their own).
func useKeysAt(r, c int) {
    if len(editor.Screens) > 0 {
        if s := screenAt(r, c); s >= 1 && s <= len(editor.Screens) {
            UseKeys(KeymapOf(editor.Screens[s-1].View))
        }
    }
}

// MouseEvent handles a mouse report, returning either a bound mouse
// key name to dispatch through scrRead or a built-in AID ("WHEELUP",
// "WHEELDOWN", "SCROLLLEFT", "SCROLLRIGHT", "MARKDRAG").
func MouseEvent() (string, string) {
    b, x, y, press := Kbd.Mouse[0], Kbd.Mouse[1], Kbd.Mouse[2], Kbd.Mouse[3]
    mn, kind := MouseKeyName(b)
    if kind == "wheel" {
        useKeysAt(y, x)
        scrKeyPos = &[2]int{y, x}
        if mouseKeyBound(mn) {
            return mn, ""
        }
        switch b & 3 {
        case 0:
            return "", "WHEELUP"
        case 1:
            return "", "WHEELDOWN"
        case 2:
            return "", "SCROLLLEFT"
        }
        return "", "SCROLLRIGHT"
    }
    if b&32 != 0 {
        // (a drag: the block marked as it goes, so it shows as it grows)
        if kind == "left" && editor.Scr.Drag != nil && (editor.Scr.Dragto == nil || editor.Scr.Dragto[0] != y || editor.Scr.Dragto[1] != x) {
            editor.Scr.Dragto = []int{y, x}
            if y != editor.Scr.Drag[0] || x != editor.Scr.Drag[1] {
                editor.Scr.Marked = [5]int{editor.Scr.Drag[0], editor.Scr.Drag[1], y, x, editor.Scr.Drag[2]}
                return "", "MARKDRAG"
            }
        }
        return "", ""
    }
    if kind == "left" {
        if press != 0 {
            editor.Scr.MouseDown = mn
            editor.Scr.MouseDownPos = [2]int{y, x}
            if scrInputAt(y, x, "", 0) {
                editor.Scr.Crow, editor.Scr.Ccol = y, x
                m := 0
                if b&24 != 0 {
                    m = 1
                }
                editor.Scr.Drag = []int{y, x, m}
            } else {
                editor.Scr.Drag = nil
            }
            editor.Scr.Dragto = nil
            return "", ""
        }
        dragged := editor.Scr.Drag != nil &&
            ((editor.Scr.Dragto != nil && (editor.Scr.Dragto[0] != editor.Scr.Drag[0] || editor.Scr.Dragto[1] != editor.Scr.Drag[1])) ||
                y != editor.Scr.Drag[0] || x != editor.Scr.Drag[1])
        if dragged {
            editor.Scr.Marked = [5]int{editor.Scr.Drag[0], editor.Scr.Drag[1], y, x, editor.Scr.Drag[2]}
            editor.Scr.Drag, editor.Scr.Dragto, editor.Scr.MouseDown = nil, nil, ""
            return "", "MARKDRAG"
        }
        down, pos := editor.Scr.MouseDown, editor.Scr.MouseDownPos
        editor.Scr.Drag, editor.Scr.Dragto, editor.Scr.MouseDown = nil, nil, ""
        if down != "" {
            useKeysAt(pos[0], pos[1])
            scrKeyPos = &[2]int{pos[0], pos[1]}
            // (the cursor where the button went down, as what it does is
            // looked up there)
            if mouseKeyBound(down) {
                scrClickCursor(pos[0], pos[1])
                return down, ""
            }
        }
        return "", ""
    }
    if kind == "button" {
        if press == 0 {
            return "", ""
        }
        editor.Scr.Drag, editor.Scr.Dragto, editor.Scr.MouseDown = nil, nil, ""
        useKeysAt(y, x)
        scrKeyPos = &[2]int{y, x}
        if mouseKeyBound(mn) {
            scrClickCursor(y, x)
            return mn, ""
        }
        return "", ""
    }
    return "", ""
}
