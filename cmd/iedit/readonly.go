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

package main

const roMessage = "File is read-only (SET READONLY OFF to change it)"

// roRefused: a change to a read-only file was refused.
var roRefused bool

// roSnapshot is the change counts of the files in the ring.
func roSnapshot() map[*FData][2]int {
    m := map[*FData][2]int{}
    for _, w := range ring {
        m[w.fd] = [2]int{w.fd.alt, w.fd.altAuto}
    }
    return m
}

// roRestore puts the read-only files' change counts back as they were.
func roRestore(m map[*FData][2]int) {
    for fd, c := range m {
        if fd.readonly {
            fd.alt, fd.altAuto = c[0], c[1]
        }
    }
}

func setReadonly(v *View, s string) (string, bool) { return setOnoff(v, s, &v.fd.readonly, 0) }

func qReadonly(v *View, a string) (*QRes, bool) { return qr("READONLY", onOff(v.fd.readonly)) }
