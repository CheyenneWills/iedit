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

package main

import (
    "bufio"
    "crypto/sha256"
    "encoding/hex"
    "io"
    "os"
    "path/filepath"
    "sort"
    "strings"
    "syscall"
    "time"
)

// JInfo is a file's journal information.
type JInfo struct {
    path    string
    file    *os.File
    pend    [][]string
    gap     bool
    off     bool
    recover string // the set-aside journal to RECOVER from, or ""
}

// journalDir is the journal directory (made if need be).
func journalDir() (string, bool) {
    d, ok := stateDir()
    if !ok {
        return "", false
    }
    d += "/iedit/journal"
    if !makeDirs(d) {
        return "", false
    }
    return d, true
}

// journalOf is the journal information of view v's file.
func journalOf(v *View) (*JInfo, bool) {
    if v.fd.memory {
        return nil, false
    }
    if v.fd.journal == nil {
        p, ok := journalPath(v.fname)
        if !ok {
            return nil, false
        }
        v.fd.journal = &JInfo{path: p}
    }
    return v.fd.journal, true
}

// pathFileName is the name of a file kept for path in a state directory:
// the path with % as %% and / as % -- or, if that is too long to be a
// file's name (255 bytes), its last 150 bytes after a hash of the whole.
func pathFileName(path string) string {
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

// journalPath is the journal of the file called name.
func journalPath(name string) (string, bool) {
    d, ok := journalDir()
    if !ok {
        return "", false
    }
    return d + "/" + pathFileName(canonical(name)), true
}

// journalNote notes a change to view v's file.
func journalNote(v *View, entry []string) {
    j, ok := journalOf(v)
    if !ok {
        return
    }
    if !v.fd.journalOn || j.off {
        j.gap = true
        return
    }
    j.pend = append(j.pend, entry)
}

// journalFlush writes what has changed in view v's file to its journal.
func journalFlush(v *View) {
    j := v.fd.journal
    if j == nil || (len(j.pend) == 0 && !j.gap) || j.off {
        return
    }
    retry := j.gap && j.file != nil
    if j.file == nil {
        // (locked before it is emptied: another editor may have it)
        f, err := os.OpenFile(j.path, os.O_WRONLY|os.O_CREATE, 0600)
        if err != nil {
            j.off = true
            msgUTF8(v, "Unable to write the journal "+j.path+errnoText(err))
            return
        }
        if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
            f.Close()
            j.off = true
            msg(v, "This file is being edited in another editor too; no journal is kept for it here")
            return
        }
        f.Truncate(0)
        j.file = f
        os.Chmod(j.path, 0600)
        size, mtime := "-", "-"
        if st, ok := fileStat(v.fname); ok {
            size, mtime = itoa(int(st.size)), itoa(int(st.mtime))
        }
        if _, err := f.WriteString("IEDIT JOURNAL 1\nFILE " + canonical(v.fname) + "\nBASE " + size + " " + mtime +
            "\nPID " + itoa(os.Getpid()) + "\n"); err != nil {
            j.file = nil
            os.Remove(j.path)
            f.Close()
            j.off = true
            msgUTF8(v, "Unable to write the journal "+j.path+errnoText(err))
            return
        }
        // (renamed and not yet saved: its lines came from another file, so
        // its journal must start with the whole text, not diffs against np)
        if v.fd.renamed {
            j.gap = true
        }
    }
    // (after a write that failed, or a rename, the whole file, so that the
    // journal is whole on its own)
    if j.gap {
        e := []string{"Z " + itoa(v.nl())}
        for _, l := range v.fd.lines {
            e = append(e, rawText(v, l.text))
        }
        j.pend = [][]string{e}
        j.gap = false
    }
    var b strings.Builder
    for _, e := range j.pend {
        for _, x := range e {
            b.WriteString(x + "\n")
        }
    }
    j.pend = nil
    at, _ := j.file.Seek(0, io.SeekCurrent)
    if _, err := j.file.WriteString(b.String()); err != nil {
        // (a disk full: what was half written is taken off, and the next
        // write is the whole file)
        j.file.Truncate(at)
        j.file.Seek(at, io.SeekStart)
        if !retry {
            msgUTF8(v, "Unable to write the journal "+j.path+errnoText(err)+"; it is written again at the next change")
        }
        j.gap = true
    }
}

// journalEnd: the file has been saved, or quit: its journal is no
// longer needed.
func journalEnd(v *View) {
    j := v.fd.journal
    if j == nil || j.off {
        return
    }
    // (only a journal this editor wrote, and holds locked, is its own to
    // remove -- another editor's may be there by the same name -- and it
    // is removed before it is let go)
    if j.file != nil {
        os.Remove(j.path)
        j.file.Close()
    }
    j.file = nil
    j.pend = nil
    j.gap = false
}

// journalCheck: view v's file has been read: if a journal was left for
// it, set it aside for RECOVER and say so.
func journalCheck(v *View) {
    j, ok := journalOf(v)
    if !ok {
        return
    }
    switch journalSetAside(j) {
    case "LOCKED":
        j.off = true
        msg(v, "This file is being edited by process "+journalHeader(j.path)["PID"]+" too; no journal is kept for it here")
        return
    case "FULL":
        j.off = true
        msg(v, "Too many earlier sessions' changes are kept for this file (JOURNAL LIST, JOURNAL CLEAN); no journal is kept for it here")
        journalOffer(v, j)
        return
    }
    journalOffer(v, j)
}

// journalSetAside sets journal j.path, if there is one, aside as an
// earlier session's changes: "" (done, or none), "LOCKED" (another
// editor has it) or "FULL" (no slot for it).  It is locked while it is
// set aside: another editor taking it up between a look and the rename
// cannot lose it.
func journalSetAside(j *JInfo) string {
    f, err := os.Open(j.path)
    if err != nil {
        return ""
    }
    defer f.Close()
    if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
        if p, _ := integer(journalHeader(j.path)["PID"]); p != os.Getpid() {
            return "LOCKED"
        }
    }
    slot, ok := recoverSlot(j)
    if !ok {
        return "FULL"
    }
    os.Rename(j.path, slot)
    return ""
}

// journalOffer says so if an earlier session's changes to v's file are
// kept, and makes the first of them the one JOURNAL RECOVER takes.
func journalOffer(v *View, j *JInfo) {
    j.recover = ""
    c := recoverCandidates(v, j)
    if len(c) == 0 {
        return
    }
    old := c[0]
    h := journalHeader(old)
    base := "- -"
    if st, ok := fileStat(v.fname); ok {
        base = itoa(int(st.size)) + " " + itoa(int(st.mtime))
    }
    why := ""
    if base != h["BASE"] {
        why = " (the file has changed since)"
    }
    more := ""
    if len(c) > 1 {
        more = " (" + itoa(len(c)) + " sessions' kept: one at a time)"
    }
    j.recover = old
    msg(v, "There are unsaved changes from an earlier session"+why+more+
        ": JOURNAL RECOVER puts them back, JOURNAL DISCARD forgets them")
}

// recoverDir is where journals of earlier sessions are set aside: a
// directory of its own beside the journals, so that none can have the
// name of another file's journal (as name.recover could: the journal of
// a file called name.recover).
func recoverDir(j *JInfo) string {
    return filepath.Join(filepath.Dir(j.path), "recover")
}

// recoverCandidates is the journals of earlier sessions kept for v's file,
// oldest name first: recover/NAME, NAME.2 ... NAME.9, and one set aside
// under the old name NAME.recover if it is this file's.
func recoverCandidates(v *View, j *JInfo) []string {
    d, base := recoverDir(j), filepath.Base(j.path)
    var c []string
    for k := 1; k <= 9; k++ {
        p := filepath.Join(d, base)
        if k > 1 {
            p += "." + itoa(k)
        }
        if fileExists(p) {
            c = append(c, p)
        }
    }
    legacy := j.path + ".recover"
    if fileExists(legacy) && journalHeader(legacy)["FILE"] == canonical(v.fname) {
        c = append(c, legacy)
    }
    return c
}

// recoverSlot is a name free in recoverDir for j's journal to be set
// aside under.
func recoverSlot(j *JInfo) (string, bool) {
    d, base := recoverDir(j), filepath.Base(j.path)
    if !makeDirs(d) {
        return "", false
    }
    os.Chmod(d, 0700)
    for k := 1; k <= 9; k++ {
        p := filepath.Join(d, base)
        if k > 1 {
            p += "." + itoa(k)
        }
        if !fileExists(p) {
            return p, true
        }
    }
    return "", false
}

// journalHeader is the header of journal name: FILE, BASE, PID.
func journalHeader(name string) map[string]string {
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
        if n, ok := integer(p); ok {
            t["PID"] = itoa(n)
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

// cmdJournal: JOURNAL [STATUS] | RECOVER | DISCARD | ON | OFF | LIST |
// CLEAN [days|*].
func cmdJournal(v *View, s string) (string, bool) {
    w := wordList(s)
    a := "STATUS"
    if len(w) > 0 {
        a = upper(w[0])
    }
    if abbrev(a, "CLEAN", 5) && len(w) <= 2 {
        d := ""
        if len(w) == 2 {
            d = w[1]
        }
        return journalClean(v, d)
    }
    if len(w) > 1 {
        return badOperand(v, w[1])
    }
    if abbrev(a, "LIST", 4) {
        return journalList(v)
    }
    if a == "ON" || a == "OFF" {
        return setJournal(v, s)
    }
    j, ok := journalOf(v)
    if !ok {
        return emsg(v, "No journal directory")
    }
    if abbrev(a, "STATUS", 1) {
        m := "JOURNAL " + onOff(v.fd.journalOn)
        if j.off {
            m += " (another editor has the file)"
        }
        m += ": " + j.path
        if j.recover != "" {
            m += "; an earlier session's changes can be recovered"
        }
        msgUTF8(v, m)
        return succeed()
    }
    if j.recover == "" {
        return emsg(v, "Nothing to recover")
    }
    if abbrev(a, "DISCARD", 1) {
        os.Remove(j.recover)
        msg(v, "The earlier session's changes are forgotten")
        journalOffer(v, j) // (another's, if more were kept)
        return succeed()
    }
    if abbrev(a, "RECOVER", 1) {
        return journalRecover(v, j)
    }
    return badOperand(v, s)
}

// journalRecover replays the set-aside journal of view v's file.
func journalRecover(v *View, j *JInfo) (string, bool) {
    // (refused before the replay: its changes would be refused one by
    // one, and the journal then deleted with none of them made)
    if v.fd.readonly {
        return emsg(v, roMessage)
    }
    data, err := os.ReadFile(j.recover)
    if err != nil {
        return emsgUTF8(v, "Unable to read "+j.recover)
    }
    // (lines end in LF only: a CR in one is the line's, BFSLINE NL)
    lines := strings.Split(string(data), "\n")
    if len(lines) > 0 && lines[len(lines)-1] == "" {
        lines = lines[:len(lines)-1]
    }
    if len(lines) < 4 || lines[0] != "IEDIT JOURNAL 1" {
        return emsgUTF8(v, "Not a journal: "+j.recover)
    }
    i := 4
    next := func() (string, bool) {
        if i >= len(lines) {
            return "", false
        }
        i++
        return lines[i-1], true
    }
    done := 0
loop:
    for {
        l, ok := next()
        if !ok {
            break
        }
        w := wordList(l)
        k0 := ""
        if len(w) > 0 {
            k0 = w[0]
        }
        switch k0 {
        case "R":
            l, ok := next()
            if !ok {
                break loop
            }
            if len(w) > 1 {
                if k, ok := integer(w[1]); ok && 1 <= k && k <= v.nl() {
                    replaceLine(v, k, decodeOr(v.codec, l))
                }
            }
        case "I", "Z":
            idx := 1
            if k0 == "I" {
                idx = 2
            }
            if idx >= len(w) {
                break loop
            }
            n, ok := integer(w[idx])
            if !ok || n < 0 {
                break loop
            }
            var nw []string
            for c := 0; c < n; c++ {
                l, ok := next()
                if !ok {
                    break
                }
                nw = append(nw, decodeOr(v.codec, l))
            }
            if len(nw) < n {
                break loop
            }
            if k0 == "Z" {
                deleteLines(v, 1, v.nl())
                insertLines(v, 0, nw, nil)
            } else {
                // (a journal is read from a file: its numbers are not
                // trusted past the lines there are)
                a, _ := integer(w[1])
                insertLines(v, imax(0, imin(a, v.nl())), nw, nil)
            }
        case "D":
            if len(w) >= 3 {
                a, _ := integer(w[1])
                b, _ := integer(w[2])
                if 1 <= a && a <= v.nl() && b > 0 {
                    deleteLines(v, a, b)
                }
            }
        default:
            break loop
        }
        done++
    }
    if done == 0 {
        return emsgUTF8(v, "No changes could be recovered from "+j.recover+"; it is kept (JOURNAL DISCARD forgets it)")
    }
    v.fd.alt++
    v.cur = imin(v.cur, v.nl())
    // (the changes in this session's journal before the old one goes)
    journalFlush(v)
    os.Remove(j.recover)
    msg(v, itoa(done)+" change(s) recovered")
    journalOffer(v, j)
    return succeed()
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
    for _, w := range ring {
        if x := w.fd.journal; x != nil {
            mine[x.path] = true
            if x.recover != "" {
                mine[x.recover] = true
            }
        }
    }
    var out []jfile
    names := dirFiles(d)
    sort.Strings(names)
    // (and those of earlier sessions set aside)
    rd := filepath.Join(d, "recover")
    aside := dirFiles(rd)
    sort.Strings(aside)
    for _, n := range aside {
        names = append(names, "recover/"+n)
    }
    for _, n := range names {
        p := d + "/" + n
        st, ok := fileStat(p)
        if !ok || isDir(p) {
            continue
        }
        h := journalHeader(p)
        state := "left"
        pid, hasPid := 0, false
        if x, ok := h["PID"]; ok {
            pid, hasPid = integer(x)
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

// journalList: JOURNAL LIST.
func journalList(v *View) (string, bool) {
    l, ok := journalFiles()
    if !ok {
        return emsg(v, "No journal directory")
    }
    if len(l) == 0 {
        msg(v, "No journals")
        return succeed()
    }
    for _, x := range l {
        m := right(itoa(x.age), 4) + "d " + left(x.state, 9) + " " + x.file
        if !fileExists(x.file) {
            m += " (the file is gone)"
        }
        msgUTF8(v, m)
    }
    return succeed()
}

// journalClean: JOURNAL CLEAN [days|*].
func journalClean(v *View, days string) (string, bool) {
    d := 30
    if days == "*" {
        d = 0
    } else if days != "" {
        k, ok := integer(days)
        if !ok || k < 0 {
            return badOperand(v, days)
        }
        d = k
    }
    l, ok := journalFiles()
    if !ok {
        return emsg(v, "No journal directory")
    }
    n := 0
    for _, x := range l {
        if (x.state == "left" || x.state == "set aside") && x.age >= d {
            if os.Remove(x.path) == nil {
                n++
            }
        }
    }
    msg(v, itoa(n)+" journal(s) deleted")
    return succeed()
}

// setJournal: JOURNAL ON|OFF.
func setJournal(v *View, s string) (string, bool) {
    if _, ok := setOnoff(v, s, &v.fd.journalOn, 0); !ok {
        return failed()
    }
    if !v.fd.journalOn {
        journalEnd(v)
    }
    return succeed()
}

func qJournal(v *View, a string) (*QRes, bool) {
    p := "(none)"
    if v.fd.journal != nil {
        p = v.fd.journal.path
    }
    return qr("JOURNAL", onOff(v.fd.journalOn), p)
}
