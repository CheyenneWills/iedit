// The journal of unsaved changes.
//
// With SET JOURNAL ON (the default) every change to a file is
// added to a journal file as it is made (written out after each
// attention), so that if the editor is killed, or the terminal goes, the
// changes are not lost.  Saving the file, or quitting it, deletes the
// journal.
//
// When a file is edited and a journal for it is found, the journal is set
// aside and a message says so: JOURNAL RECOVER puts the changes back,
// JOURNAL DISCARD forgets them.  If the editor that wrote the journal is
// still running, the journal is left alone and this editor keeps none.
// An editor holds a lock (flock) on each journal it is writing, which
// the system takes away when the editor ends however it ends; a journal
// that is locked is in use.
//
// The journals are in $XDG_STATE_HOME/iedit/journal, named after the
// file's full path with each / as %.  A journal is lines of text:
//
//	IEDIT JOURNAL 1
//	FILE path
//	BASE size mtime
//	PID n
//	R line          line is replaced by the next line
//	I after n       the next n lines go after line after
//	D first n       n lines from first are deleted
//	Z n             the file is now the next n lines
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

import (
    "bufio"
    "crypto/sha256"
    "encoding/hex"
    "errors"
    "io"
    "os"
    "path/filepath"
    "sort"
    "strings"
    "syscall"
    "time"

    "iedit/internal/config"
    "iedit/internal/utils"
)

// JInfo is a file's journal information.
type JInfo struct {
    Path    string
    File    *os.File
    pend    [][]string
    Gap     bool
    Off     bool
    Recover string // the set-aside journal to RECOVER from, or ""
}

// journalDir is the journal directory (made if need be).
func journalDir() (string, bool) {
    d, ok := config.StateDir()
    if !ok {
        return "", false
    }
    d += "/iedit/journal"
    if !config.MakeDirs(d) {
        return "", false
    }
    return d, true
}

// JournalOf is the journal information of view v's file.
func JournalOf(v *View) (*JInfo, bool) {
    if v.Fd.Memory {
        return nil, false
    }
    if v.Fd.Journal == nil {
        p, ok := JournalPath(v.Fname)
        if !ok {
            return nil, false
        }
        v.Fd.Journal = &JInfo{Path: p}
    }
    return v.Fd.Journal, true
}

// PathFileName is the name of a file kept for path in a state directory:
// the path with % as %% and / as % -- or, if that is too long to be a
// file's name (255 bytes), its last 150 bytes after a hash of the whole.
func PathFileName(path string) string {
    n := strings.ReplaceAll(strings.ReplaceAll(path, "%", "%%"), "/", "%")
    if len(n) <= 200 {
        return n
    }
    h := sha256.Sum256([]byte(n))
    i := len(n) - 150
    for i < len(n) && n[i]&0xC0 == 0x80 {
        i++
    }
    return hex.EncodeToString(h[:8]) + "%" + n[i:]
}

// JournalPath is the journal of the file called name.
func JournalPath(name string) (string, bool) {
    d, ok := journalDir()
    if !ok {
        return "", false
    }
    return d + "/" + PathFileName(Canonical(name)), true
}

// journalNote notes a change to view v's file.
func journalNote(v *View, entry []string) {
    j, ok := JournalOf(v)
    if !ok {
        return
    }
    if !v.Fd.JournalOn || j.Off {
        j.Gap = true
        return
    }
    j.pend = append(j.pend, entry)
}

// JournalFlush writes what has changed in view v's file to its journal.
func JournalFlush(v *View) {
    j := v.Fd.Journal
    if j == nil || (len(j.pend) == 0 && !j.Gap) || j.Off {
        return
    }
    retry := j.Gap && j.File != nil
    if j.File == nil {
        // (locked before it is emptied: another editor may have it)
        f, err := JournalOpenLocked(j.Path)
        if err != nil {
            j.Off = true
            MsgUTF8(v, "Unable to write the journal "+j.Path+ErrnoText(err))
            return
        }
        if f == nil {
            j.Off = true
            Msg(v, "This file is being edited in another editor too; no journal is kept for it here")
            return
        }
        f.Truncate(0)
        j.File = f
        os.Chmod(j.Path, 0600)
        size, mtime := "-", "-"
        if st, ok := ReadFileStat(v.Fname); ok {
            size, mtime = utils.Itoa(int(st.Size)), utils.Itoa(int(st.mtime))
        }
        if _, err := f.WriteString("IEDIT JOURNAL 1\nFILE " + Canonical(v.Fname) + "\nBASE " + size + " " + mtime +
            "\nPID " + utils.Itoa(os.Getpid()) + "\n"); err != nil {
            j.File = nil
            os.Remove(j.Path)
            f.Close()
            j.Off = true
            MsgUTF8(v, "Unable to write the journal "+j.Path+ErrnoText(err))
            return
        }
        // (renamed and not yet saved: its lines came from another file, so
        // its journal must start with the whole text, not diffs against np)
        if v.Fd.renamed {
            j.Gap = true
        }
    }
    // (after a write that failed, or a rename, the whole file, so that the
    // journal is whole on its own)
    if j.Gap {
        e := []string{"Z " + utils.Itoa(v.Nl())}
        for _, l := range v.Fd.Lines {
            e = append(e, RawText(v, l.Text))
        }
        j.pend = [][]string{e}
        j.Gap = false
    }
    var b strings.Builder
    for _, e := range j.pend {
        for _, x := range e {
            b.WriteString(x + "\n")
        }
    }
    j.pend = nil
    at, _ := j.File.Seek(0, io.SeekCurrent)
    if _, err := j.File.WriteString(b.String()); err != nil {
        // (a disk full: what was half written is taken off, and the next
        // write is the whole file)
        j.File.Truncate(at)
        j.File.Seek(at, io.SeekStart)
        if !retry {
            MsgUTF8(v, "Unable to write the journal "+j.Path+ErrnoText(err)+"; it is written again at the next change")
        }
        j.Gap = true
    }
}

// JournalEnd: the file has been saved, or quit: its journal is no
// longer needed.
func JournalEnd(v *View) {
    j := v.Fd.Journal
    if j == nil || j.Off {
        return
    }
    // (only a journal this editor wrote, and holds locked, is its own to
    // remove -- another editor's may be there by the same name -- and it
    // is removed before it is let go)
    if j.File != nil {
        os.Remove(j.Path)
        j.File.Close()
    }
    j.File = nil
    j.pend = nil
    j.Gap = false
}

// journalCheck: view v's file has been read: if a journal was left for
// it, set it aside for RECOVER and say so.
func journalCheck(v *View) {
    j, ok := JournalOf(v)
    if !ok {
        return
    }
    switch JournalSetAside(j) {
    case "LOCKED":
        j.Off = true
        Msg(v, "This file is being edited by process "+JournalHeader(j.Path)["PID"]+" too; no journal is kept for it here")
        return
    case "FULL":
        j.Off = true
        Msg(v, "Too many earlier sessions' changes are kept for this file (JOURNAL LIST, JOURNAL CLEAN); no journal is kept for it here")
        JournalOffer(v, j)
        return
    case "FAILED":
        j.Off = true
        MsgUTF8(v, "Unable to set aside the journal "+j.Path+"; no journal is kept for this file here")
        return
    }
    JournalOffer(v, j)
}

// JournalSetAside sets journal j.path, if there is one, aside as an
// earlier session's changes: "" (done, or none), "LOCKED" (another
// editor has it) or "FULL" (no slot for it).  It is locked while it is
// set aside: another editor taking it up between a look and the rename
// cannot lose it.
func JournalSetAside(j *JInfo) string {
    f, err := os.Open(j.Path)
    if err != nil {
        return ""
    }
    defer f.Close()
    if !journalLock(f) {
        if p, _ := utils.Integer(JournalHeader(j.Path)["PID"]); p != os.Getpid() {
            return "LOCKED"
        }
    }
    // (another editor set it aside between the open and the lock: not
    // there now)
    if !JournalStill(f, j.Path) {
        return ""
    }
    // (linked, then removed: a slot another editor took at the same time
    // is not written over)
    for k := 0; k < 9; k++ {
        slot, ok := RecoverSlot(j)
        if !ok {
            return "FULL"
        }
        if err := os.Link(j.Path, slot); err == nil {
            os.Remove(j.Path)
            return ""
        } else if !errors.Is(err, os.ErrExist) {
            return "FAILED"
        }
    }
    return "FULL"
}

// journalLock locks journal file f for writing it, waiting a moment if
// the lock is held briefly (JOURNAL LIST's look); false if another
// editor holds it.
func journalLock(f *os.File) bool {
    for k := 0; ; k++ {
        if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
            return true
        }
        if k == 3 {
            return false
        }
        time.Sleep(20 * time.Millisecond)
    }
}

// JournalStill: is open file f still the one called path?
func JournalStill(f *os.File, path string) bool {
    a, err1 := f.Stat()
    b, err2 := os.Stat(path)
    return err1 == nil && err2 == nil && os.SameFile(a, b)
}

// JournalOpenLocked opens journal path to write it, locked: nil (and no
// error) if another editor has it locked.  One set aside between the
// open and the lock is not taken: the path is opened again.
func JournalOpenLocked(path string) (*os.File, error) {
    for k := 0; k < 3; k++ {
        f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0600)
        if err != nil {
            return nil, err
        }
        if !journalLock(f) {
            f.Close()
            return nil, nil
        }
        if JournalStill(f, path) {
            return f, nil
        }
        f.Close()
    }
    return nil, nil
}

// JournalOffer says so if an earlier session's changes to v's file are
// kept, and makes the first of them the one JOURNAL RECOVER takes.
func JournalOffer(v *View, j *JInfo) {
    j.Recover = ""
    c := recoverCandidates(v, j)
    if len(c) == 0 {
        return
    }
    old := c[0]
    h := JournalHeader(old)
    base := "- -"
    if st, ok := ReadFileStat(v.Fname); ok {
        base = utils.Itoa(int(st.Size)) + " " + utils.Itoa(int(st.mtime))
    }
    why := ""
    if base != h["BASE"] {
        why = " (the file has changed since)"
    }
    more := ""
    if len(c) > 1 {
        more = " (" + utils.Itoa(len(c)) + " sessions' kept: one at a time)"
    }
    j.Recover = old
    Msg(v, "There are unsaved changes from an earlier session"+why+more+
        ": JOURNAL RECOVER puts them back, JOURNAL DISCARD forgets them")
}

// RecoverDir is where journals of earlier sessions are set aside: a
// directory of its own beside the journals, so that none can have the
// name of another file's journal (as name.recover could: the journal of
// a file called name.recover).
func RecoverDir(j *JInfo) string {
    return filepath.Join(filepath.Dir(j.Path), "recover")
}

// recoverCandidates is the journals of earlier sessions kept for v's file,
// oldest name first: recover/NAME, NAME.2 ... NAME.9, and one set aside
// under the old name NAME.recover if it is this file's.
func recoverCandidates(v *View, j *JInfo) []string {
    d, base := RecoverDir(j), filepath.Base(j.Path)
    var c []string
    for k := 1; k <= 9; k++ {
        p := filepath.Join(d, base)
        if k > 1 {
            p += "." + utils.Itoa(k)
        }
        if utils.FileExists(p) {
            c = append(c, p)
        }
    }
    legacy := j.Path + ".recover"
    if utils.FileExists(legacy) && JournalHeader(legacy)["FILE"] == Canonical(v.Fname) {
        c = append(c, legacy)
    }
    return c
}

// RecoverSlot is a name free in recoverDir for j's journal to be set
// aside under.
func RecoverSlot(j *JInfo) (string, bool) {
    d, base := RecoverDir(j), filepath.Base(j.Path)
    if !config.MakeDirs(d) {
        return "", false
    }
    os.Chmod(d, 0700)
    for k := 1; k <= 9; k++ {
        p := filepath.Join(d, base)
        if k > 1 {
            p += "." + utils.Itoa(k)
        }
        if !utils.FileExists(p) {
            return p, true
        }
    }
    return "", false
}

// JournalHeader is the header of journal name: FILE, BASE, PID.
func JournalHeader(name string) map[string]string {
    t := map[string]string{}
    f, err := os.Open(name)
    if err != nil {
        return t
    }
    defer f.Close()
    r := bufio.NewReader(f)
    for i := 0; i < 4; i++ {
        l, err := r.ReadString('\n')
        if l == "" && err != nil {
            break
        }
        l = strings.TrimSuffix(l, "\n")
        if k := strings.IndexByte(l, ' '); k >= 0 {
            t[l[:k]] = l[k+1:]
        }
    }
    if p, ok := t["PID"]; ok {
        if n, ok := utils.Integer(p); ok {
            t["PID"] = utils.Itoa(n)
        } else {
            delete(t, "PID")
        }
    }
    return t
}

// journalLocked: does another editor (or another view here) hold the
// lock on journal path -- is it writing it?
func journalLocked(path string) bool {
    f, err := os.Open(path)
    if err != nil {
        return false
    }
    defer f.Close()
    if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil {
        return true
    }
    syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
    return false
}

// JournalRecover replays the set-aside journal of view v's file.
func JournalRecover(v *View, j *JInfo) (string, bool) {
    // (refused before the replay: its changes would be refused one by
    // one, and the journal then deleted with none of them made)
    if v.Fd.Readonly {
        return Emsg(v, RoMessage)
    }
    data, err := os.ReadFile(j.Recover)
    if err != nil {
        return EmsgUTF8(v, "Unable to read "+j.Recover)
    }
    // (lines end in LF only: a CR in one is the line's, BFSLINE NL)
    lines := strings.Split(string(data), "\n")
    if len(lines) > 0 && lines[len(lines)-1] == "" {
        lines = lines[:len(lines)-1]
    }
    if len(lines) < 4 || lines[0] != "IEDIT JOURNAL 1" {
        return EmsgUTF8(v, "Not a journal: "+j.Recover)
    }
    done := journalReplay(v, &jReader{lines: lines, i: 4})
    if done == 0 {
        return EmsgUTF8(v, "No changes could be recovered from "+j.Recover+"; it is kept (JOURNAL DISCARD forgets it)")
    }
    v.Fd.Alt++
    v.Cur = utils.Imin(v.Cur, v.Nl())
    // (the changes in this session's journal before the old one goes --
    // kept if they could not be written there)
    JournalFlush(v)
    if nj := v.Fd.Journal; v.Fd.JournalOn && (nj == nil || nj.Off || nj.File == nil || nj.Gap) {
        Msg(v, utils.Itoa(done)+" change(s) recovered; the old journal is kept, as this session's could not be written")
        return Succeed()
    }
    os.Remove(j.Recover)
    Msg(v, utils.Itoa(done)+" change(s) recovered")
    JournalOffer(v, j)
    return Succeed()
}

// jReader reads a journal's lines in turn.
type jReader struct {
    lines []string
    i     int // (the next, from 0)
}

// next is the journal's next line; false at its end.
func (r *jReader) next() (string, bool) {
    if r.i >= len(r.lines) {
        return "", false
    }
    r.i++
    return r.lines[r.i-1], true
}

// nextN is the journal's next n lines, decoded into the file's
// characters; false if there are not that many.
func (r *jReader) nextN(v *View, n int) ([]string, bool) {
    var nw []string
    for c := 0; c < n; c++ {
        l, ok := r.next()
        if !ok {
            return nil, false
        }
        nw = append(nw, DecodeOr(v.Codec, l))
    }
    return nw, true
}

// journalReplay makes the changes the journal's records say, in order,
// until its end or a record that is damaged (the changes after it would
// go to the wrong lines): how many it made.
func journalReplay(v *View, r *jReader) int {
    done := 0
    for {
        l, ok := r.next()
        if !ok || !journalRecord(v, WordList(l), r) {
            return done
        }
        done++
    }
}

// journalRecord makes the change of one record, its header's words w
// (its text lines read from r): R n (line n replaced), I n k (k lines
// inserted after line n), Z k (the file's lines all replaced by k), D n
// k (k lines deleted from line n); false if it is damaged.  A journal
// is read from a file: its numbers are not trusted past the lines there
// are.
func journalRecord(v *View, w []string, r *jReader) bool {
    num := func(i int) (int, bool) {
        if i >= len(w) {
            return 0, false
        }
        return utils.Integer(w[i])
    }
    k0 := ""
    if len(w) > 0 {
        k0 = w[0]
    }
    switch k0 {
    case "R":
        l, ok := r.next()
        if !ok {
            return false
        }
        k, ok := num(1)
        if !ok || k < 1 || k > v.Nl() {
            return false
        }
        ReplaceLine(v, k, DecodeOr(v.Codec, l))
    case "Z":
        n, ok := num(1)
        if !ok || n < 0 {
            return false
        }
        nw, ok := r.nextN(v, n)
        if !ok {
            return false
        }
        DeleteLines(v, 1, v.Nl())
        InsertLines(v, 0, nw, nil)
    case "I":
        n, ok := num(2)
        if !ok || n < 0 {
            return false
        }
        nw, ok := r.nextN(v, n)
        if !ok {
            return false
        }
        a, ok := num(1)
        if !ok {
            return false
        }
        InsertLines(v, utils.Imax(0, utils.Imin(a, v.Nl())), nw, nil)
    case "D":
        if len(w) < 3 {
            return false
        }
        a, ok1 := num(1)
        b, ok2 := num(2)
        if !ok1 || !ok2 || a < 1 || a > v.Nl() || b <= 0 {
            return false
        }
        DeleteLines(v, a, b)
    default:
        return false
    }
    return true
}

// jfile is a journal there is.
type jfile struct {
    path  string
    file  string
    state string
    age   int
}

// journalFiles is the journals in the journal directory.
func journalFiles() ([]jfile, bool) {
    d, ok := journalDir()
    if !ok {
        return nil, false
    }
    mine := map[string]bool{}
    for _, w := range Ring {
        if x := w.Fd.Journal; x != nil {
            mine[x.Path] = true
            if x.Recover != "" {
                mine[x.Recover] = true
            }
        }
    }
    var out []jfile
    names := utils.DirFiles(d)
    sort.Strings(names)
    // (and those of earlier sessions set aside)
    rd := filepath.Join(d, "recover")
    aside := utils.DirFiles(rd)
    sort.Strings(aside)
    for _, n := range aside {
        names = append(names, "recover/"+n)
    }
    for _, n := range names {
        p := d + "/" + n
        st, ok := ReadFileStat(p)
        if !ok || config.IsDir(p) {
            continue
        }
        h := JournalHeader(p)
        state := "left"
        pid, hasPid := 0, false
        if x, ok := h["PID"]; ok {
            pid, hasPid = utils.Integer(x)
        }
        switch {
        case mine[p]:
            state = "here"
        case (!hasPid || pid != os.Getpid()) && journalLocked(p):
            state = "running"
        case strings.HasSuffix(n, ".recover") || strings.HasPrefix(n, "recover/"):
            state = "set aside"
        }
        f, ok := h["FILE"]
        if !ok {
            f = "?"
        }
        out = append(out, jfile{p, f, state, int((time.Now().Unix() - st.mtime) / 86400)})
    }
    return out, true
}

// JournalList: JOURNAL LIST.
func JournalList(v *View) (string, bool) {
    l, ok := journalFiles()
    if !ok {
        return Emsg(v, "No journal directory")
    }
    if len(l) == 0 {
        Msg(v, "No journals")
        return Succeed()
    }
    for _, x := range l {
        m := utils.Right(utils.Itoa(x.age), 4) + "d " + utils.Left(x.state, 9) + " " + x.file
        if !utils.FileExists(x.file) {
            m += " (the file is gone)"
        }
        MsgUTF8(v, m)
    }
    return Succeed()
}

// JournalClean: JOURNAL CLEAN [days|*].
func JournalClean(v *View, days string) (string, bool) {
    d := 30
    if days == "*" {
        d = 0
    } else if days != "" {
        k, ok := utils.Integer(days)
        if !ok || k < 0 {
            return BadOperand(v, days)
        }
        d = k
    }
    l, ok := journalFiles()
    if !ok {
        return Emsg(v, "No journal directory")
    }
    n := 0
    for _, x := range l {
        if (x.state == "left" || x.state == "set aside") && x.age >= d {
            if os.Remove(x.path) == nil {
                n++
            }
        }
    }
    Msg(v, utils.Itoa(n)+" journal(s) deleted")
    return Succeed()
}
