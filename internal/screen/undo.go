// Undo of what is typed before it is sent.

package screen

import "iedit/internal/editor"

// Undo of what is typed before it is sent

// scrSnap is what field f -- and the other rows of its line -- hold.
func scrSnap(f *editor.Field) []editor.SnapEnt {
    var l []editor.SnapEnt
    g := scrChainFirst(f)
    for g != nil {
        l = append(l, editor.SnapEnt{F: g, Text: g.Text, Mdt: g.Mdt, Val: g.Val, Hs: g.Hs, Tail: g.Tail})
        g = g.Cont
    }
    return l
}

// scrUndoBegin starts an undo step before a change in the field under
// the cursor.
func scrUndoBegin(kind string) *editor.UndoStep {
    fo, _, ok := scrInputField()
    if !ok || !scrInFileArea(fo) {
        return nil
    }
    var t *editor.UndoStep
    if len(editor.Scr.Undo) > 0 {
        t = editor.Scr.Undo[len(editor.Scr.Undo)-1]
    }
    if kind == "type" && t != nil && t.Kind == "type" &&
        t.Snap[0].F == scrChainFirst(fo) && t.End != nil &&
        t.End[0] == editor.Scr.Crow && t.End[1] == editor.Scr.Ccol {
        return t
    }
    t = &editor.UndoStep{Kind: kind, Snap: scrSnap(fo), Row: editor.Scr.Crow, Col: editor.Scr.Ccol}
    editor.Scr.Undo = append(editor.Scr.Undo, t)
    return t
}

func strPtrEq(a, b *string) bool {
    if a == nil || b == nil {
        return a == b
    }
    return *a == *b
}

// scrUndoEnd notes where the cursor ended -- or, if nothing changed,
// drops the step.
func scrUndoEnd(t *editor.UndoStep) {
    if t == nil {
        return
    }
    if t.End == nil {
        changed := false
        for _, x := range t.Snap {
            if x.F.Text != x.Text || x.F.Val != x.Val || !strPtrEq(x.F.Tail, x.Tail) {
                changed = true
                break
            }
        }
        if !changed {
            if len(editor.Scr.Undo) > 0 && editor.Scr.Undo[len(editor.Scr.Undo)-1] == t {
                editor.Scr.Undo = editor.Scr.Undo[:len(editor.Scr.Undo)-1]
            }
            return
        }
    }
    t.End = []int{editor.Scr.Crow, editor.Scr.Ccol}
}

// scrInFileArea: is f in the file area -- a line's text (or hex, or the
// input zone's and power typing's rows) or its prefix area?  Only typing
// there is taken back by Ctrl-Z (UNDO, REDO and Ctrl-Z act on the file);
// the command line's earlier commands come back with ?.
func scrInFileArea(f *editor.Field) bool {
    switch f.Id.Kind {
    case editor.FkData, editor.FkHex, editor.FkInput, editor.FkPower, editor.FkPowerline, editor.FkPrefix:
        return true
    }
    return false
}

// scrUndoStep takes back the last step; fails if there is none.
func scrUndoStep() bool {
    if len(editor.Scr.Undo) == 0 {
        return false
    }
    t := editor.Scr.Undo[len(editor.Scr.Undo)-1]
    editor.Scr.Undo = editor.Scr.Undo[:len(editor.Scr.Undo)-1]
    for _, x := range t.Snap {
        x.F.Text = x.Text
        x.F.Mdt = x.Mdt
        x.F.Val = x.Val
        x.F.Hs = x.Hs
        x.F.Tail = x.Tail
        if x.F.Scroll {
            scrScrollShow(x.F)
        }
    }
    editor.Scr.Crow, editor.Scr.Ccol = t.Row, t.Col
    return true
}
