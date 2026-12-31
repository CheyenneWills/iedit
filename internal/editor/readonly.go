// SET READONLY: a file whose text is not to be changed.
//
// The three primitives that change a file's text (replaceLine, insertLines
// and deleteLines) refuse for a read-only file and note it in roRefused;
// a command that tried fails with roMessage, and the change counts (ALT)
// its attempt raised are put back.  UNDO and REDO refuse too.  The text
// is not protected on the screen -- the cursor goes there, to mark a
// block or the like -- but what is typed over it is refused at Enter, and
// shown again as it was.  Saving it, RELOAD, marks,
// tags and selection levels are not changes to the text, and are let be.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

const RoMessage = "File is read-only (SET READONLY OFF to change it)"

// RoRefused: a change to a read-only file was refused.
var RoRefused bool

// RoSnapshot is the change counts of the files in the ring.
func RoSnapshot() map[*FData][2]int {
    m := map[*FData][2]int{}
    for _, w := range Ring {
        m[w.Fd] = [2]int{w.Fd.Alt, w.Fd.AltAuto}
    }
    return m
}

// RoRestore puts the read-only files' change counts back as they were.
func RoRestore(m map[*FData][2]int) {
    for fd, c := range m {
        if fd.Readonly {
            fd.Alt, fd.AltAuto = c[0], c[1]
        }
    }
}

// RefuseReadonly: is view v's file read-only?  Said, if so.  For the
// commands that would add or move lines and go on with them: they refuse
// before they start, not part way.
func RefuseReadonly(v *View) bool {
    if !v.Fd.Readonly {
        return false
    }
    Emsg(v, RoMessage)
    return true
}
