// Saving files.
//
// SAVE and FILE write to a temporary file in the same directory and then
// rename it over the file, so a crash or a full disk never leaves a file
// half written.  The file's permission bits and group are kept, and if
// the name is a symbolic link the file it points to is replaced (the link
// stays).  It is written in place instead if it has more than one hard
// link, if it is someone else's, if its group cannot be given to the new
// file, or if its directory cannot be written.
//
// SET BACKUP ON [suffix] keeps a copy of the file as it was read (once per
// session) as name || suffix.  SET TIMECHECK ON refuses to save a file
// that has changed on disk since it was read or last saved; saving it
// again straight afterward overwrites it anyway.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

import (
    "bufio"
    "errors"
    "io"
    "math/rand/v2"
    "os"
    "path/filepath"
    "strconv"
    "strings"
    "syscall"

    "iedit/internal/config"
    "iedit/internal/utils"
)

// FileStat is what the editor needs of a file's stat.
type FileStat struct {
    mtime   int64 // seconds
    MtimeNs int64 // nanoseconds (TIMECHECK: a change within the second)
    Size    int64
    mode    os.FileMode
    nlink   uint64
    uid     int
    gid     int
    dir     bool
}

func ReadFileStat(name string) (*FileStat, bool) {
    fi, err := os.Stat(name)
    if err != nil {
        lastErr = err
        return nil, false
    }
    return toStat(fi), true
}

// toStat is what is kept of a file's status (fi) to tell later whether
// it has changed.
func toStat(fi os.FileInfo) *FileStat {
    st := &FileStat{mtime: fi.ModTime().Unix(), MtimeNs: fi.ModTime().UnixNano(), Size: fi.Size(),
        mode: fi.Mode(), dir: fi.IsDir()}
    if s, ok := fi.Sys().(*syscall.Stat_t); ok {
        st.nlink = uint64(s.Nlink)
        st.uid = int(s.Uid)
        st.gid = int(s.Gid)
    }
    return st
}

var lastErr error

// SaveFile writes view v to file name (the file it was read from if
// name is "").
func SaveFile(v *View, name string) (string, bool) {
    sameas := name == "" || Canonical(name) == Canonical(v.Fname)
    if name == "" {
        name = v.Fname
    }
    if sameas && v.Fd.Timecheck && v.Fd.diskKnown && !v.Fd.Forcesave {
        if st, ok := ReadFileStat(name); ok && (st.MtimeNs != v.Fd.diskMtime || st.Size != v.Fd.diskSize) {
            v.Fd.Forcesave = true
            return EmsgUTF8(v, "'"+name+"' has changed on disk since it was read; save again to overwrite it")
        }
    }
    // (renamed by SET FNAME/FTYPE/FMODE: not over a file there already
    // unless told)
    if sameas && v.Fd.renamed && !v.Fd.Forcesave && utils.FileExists(name) {
        return EmsgUTF8(v, "'"+name+"' already exists; use FFILE or SSAVE")
    }
    if sameas && v.Fd.Noread && !v.Fd.Forcesave {
        return EmsgUTF8(v, "'"+name+"' could not be read: saving would replace it; use FFILE or SSAVE")
    }
    v.Fd.Forcesave = false

    target, err := linkTarget(name)
    if err != nil {
        return EmsgUTF8(v, "Unable to write '"+name+"'"+ErrnoText(err))
    }
    st, hasSt := ReadFileStat(target)

    if sameas && v.Fd.Backup != "" && hasSt && !v.Fd.backedUp {
        if !copyFile(target, target+v.Fd.Backup) {
            return EmsgUTF8(v, "Unable to write the backup '"+target+v.Fd.Backup+"'")
        }
        v.Fd.backedUp = true
    }

    if !SaveInPlace(st) {
        // a new file beside it, written and on disk, then renamed over it
        // (made private while it is written, when the file had a mode of
        // its own to give it at the end)
        perm := os.FileMode(0666)
        if hasSt {
            perm = 0600
        }
        if f, tmp, err := createBeside(target, perm); err == nil {
            if err := writeAndClose(v, f); err != nil {
                os.Remove(tmp)
                return EmsgUTF8(v, "Unable to write '"+name+"'"+ErrnoText(err))
            }
            modeOK := true
            if hasSt {
                // (chown first: it clears setuid and setgid, which chmod
                // then gives back)
                if t, ok := ReadFileStat(tmp); ok && t.gid != st.gid {
                    os.Chown(tmp, st.uid, st.gid)
                }
                modeOK = os.Chmod(tmp, modeBits(st.mode)) == nil
            }
            // (a copy that cannot have the file's group and mode is not
            // put in its place: the file is written in place instead)
            t, _ := ReadFileStat(tmp)
            if modeOK && (!hasSt || (t != nil && t.gid == st.gid)) {
                err := os.Rename(tmp, target)
                if err == nil {
                    syncDir(target)
                    return Saved(v, name)
                }
                os.Remove(tmp)
                // (a file mounted on its own, or across file systems:
                // it cannot be renamed over, so it is written in place)
                if !errors.Is(err, syscall.EBUSY) && !errors.Is(err, syscall.EXDEV) {
                    return EmsgUTF8(v, "Unable to write '"+name+"'"+ErrnoText(err))
                }
            } else {
                os.Remove(tmp)
            }
        }
    }
    f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0666)
    if err != nil {
        return EmsgUTF8(v, "Unable to write '"+name+"'"+ErrnoText(err))
    }
    if err := writeAndClose(v, f); err != nil {
        return EmsgUTF8(v, "Error writing '"+name+"'"+ErrnoText(err)+"; the file may be incomplete")
    }
    return Saved(v, name)
}

// writeAndClose writes view v's lines to f, makes sure they are on disk
// (a crash just after a save must not leave the file empty), and closes
// it; the first error, if any (some, as on a full disk or NFS, show only
// at Sync or Close).
func writeAndClose(v *View, f *os.File) error {
    err := WriteLines(v, f)
    if err == nil {
        err = f.Sync()
    }
    if e := f.Close(); err == nil {
        err = e
    }
    return err
}

// linkTarget is the file name stands for, following symbolic links: the
// file a link names even if it is not there yet (saving through a link
// to a file not yet made makes that file, and keeps the link).  Fails with
// ELOOP if there are too many links or a loop.
func linkTarget(name string) (string, error) {
    p := name
    for i := 0; i < 40; i++ {
        fi, err := os.Lstat(p)
        if err != nil || fi.Mode()&os.ModeSymlink == 0 {
            return p, nil
        }
        dest, err := os.Readlink(p)
        if err != nil {
            return p, nil
        }
        if !filepath.IsAbs(dest) {
            dir := filepath.Dir(p)
            if realDir, err := filepath.EvalSymlinks(dir); err == nil {
                dir = realDir
            }
            dest = filepath.Join(dir, dest)
        }
        p = dest
    }
    return "", syscall.ELOOP
}

// createBeside makes a new file in the same directory as target, under
// a name no other file has (O_EXCL: not a link someone has put there), to
// be renamed over it, with mode perm (less the umask): 0666 for a new
// file, 0600 for one to be given another file's mode once written.
func createBeside(target string, perm os.FileMode) (*os.File, string, error) {
    var err error
    for i := 0; i < 20; i++ {
        tmp := DirPart(target) + ".~" + BasePart(target) + ".iedit-" +
            strconv.FormatUint(uint64(rand.Uint32()), 36)
        f, e := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
        if e == nil {
            return f, tmp, nil
        }
        err = e
        if !errors.Is(e, os.ErrExist) {
            break
        }
    }
    return nil, "", err
}

// syncDir makes sure the rename of a file in name's directory is on disk.
func syncDir(name string) {
    d := DirPart(name)
    if d == "" {
        d = "."
    }
    if f, err := os.Open(d); err == nil {
        f.Sync()
        f.Close()
    }
}

// SaveInPlace: must a file whose stat is st be written in place?
func SaveInPlace(st *FileStat) bool {
    if st == nil {
        return false
    }
    return st.nlink > 1 || st.uid != os.Geteuid()
}

// WriteLines writes the lines (tabs compressed, characters back to UTF-8)
// to f.
func WriteLines(v *View, f io.Writer) error {
    w := bufio.NewWriterSize(f, 65536)
    n := v.Nl()
    for i := 1; i <= n; i++ {
        l := RawText(v, v.Lt(i))
        switch v.Fd.Trailing {
        case "OFF", "REMOVE":
            l = utils.Trim(l)
        case "SINGLE":
            l = utils.Trim(l) + " "
        case "EMPTY":
            if utils.Trim(l) == "" {
                l = " "
            } else {
                l = utils.Trim(l)
            }
        }
        w.WriteString(l)
        if !(i == n && v.Fd.Noeol) {
            if v.Fd.Eol == "" {
                w.WriteByte('\n')
            } else {
                w.WriteString(v.Fd.Eol)
            }
        }
    }
    return w.Flush()
}

var LastErrText string

// ReadLines reads file name exactly: the lines, and whether the last line
// had no newline; lastErrText is why not if it cannot.
func ReadLines(name string) ([]string, bool, bool) {
    data, err := os.ReadFile(name)
    if err != nil {
        LastErrText = ErrnoText(err)
        return nil, false, false
    }
    if fi, err := os.Stat(name); err == nil && fi.IsDir() {
        LastErrText = ": Is a directory"
        return nil, false, false
    }
    s := string(data)
    var lines []string
    noeol := false
    for {
        k := strings.IndexByte(s, '\n')
        if k < 0 {
            break
        }
        lines = append(lines, s[:k])
        s = s[k+1:]
    }
    if s != "" {
        lines = append(lines, s)
        noeol = true
    }
    if lines == nil {
        lines = []string{}
    }
    return lines, noeol, true
}

// Saved notes a file was saved.
func Saved(v *View, name string) (string, bool) {
    // (a file only in memory, once written, is that file on disk)
    if v.Fd.Memory {
        v.Fd.Memory = false
        for _, w := range v.Fd.Views {
            w.Fname = name
        }
    }
    v.Fd.Alt = 0
    v.Fd.AltAuto = 0
    v.Fd.Savepos = v.Fd.Upos
    v.Fd.SavedIn = true
    if st, ok := ReadFileStat(name); ok && Canonical(name) == Canonical(v.Fname) {
        v.Fd.diskMtime = st.MtimeNs
        v.Fd.diskSize = st.Size
        v.Fd.diskKnown = true
        v.Fd.renamed, v.Fd.Noread = false, false
        LspSaved(v)
        JournalEnd(v)
        if p, ok := AutosavePath(v, true); ok {
            os.Remove(p)
        }
    }
    return Succeed()
}

// AutosaveCheck writes an AUTOSAVE copy of view v's file if due: by the
// AUTOSAVE of any of its views (SET AUTOSAVE in another screen's view of
// it counts too), the soonest.
func AutosaveCheck(v *View) {
    if v.Fd.Memory {
        return
    }
    every := v.Autosave
    for _, w := range v.Fd.Views {
        if w.Autosave != 0 && (every == 0 || w.Autosave < every) {
            every = w.Autosave
        }
    }
    if every == 0 || v.Fd.Alt-v.Fd.AltAuto < every {
        return
    }
    p, ok := AutosavePath(v, false)
    if !ok {
        return
    }
    f, tmp, err := createBeside(p, 0600)
    if err != nil {
        MsgUTF8(v, "Unable to write the AUTOSAVE copy "+p+ErrnoText(err))
        return
    }
    if err := writeAndClose(v, f); err != nil {
        os.Remove(tmp)
        MsgUTF8(v, "Unable to write the AUTOSAVE copy "+p+ErrnoText(err))
        return
    }
    os.Chmod(tmp, 0600)
    if err := os.Rename(tmp, p); err != nil {
        os.Remove(tmp)
        MsgUTF8(v, "Unable to write the AUTOSAVE copy "+p+ErrnoText(err))
        return
    }
    syncDir(p)
    v.Fd.AltAuto = v.Fd.Alt
    v.Fd.Autosaves++
}

// AutosavePath is where view v's file's AUTOSAVE copy goes.
func AutosavePath(v *View, nomake bool) (string, bool) {
    d, ok := config.StateDir()
    if !ok {
        return "", false
    }
    d += "/iedit/autosave"
    if !nomake {
        if !config.MakeDirs(d) {
            return "", false
        }
    }
    return d + "/" + PathFileName(Canonical(v.Fname)), true
}

// ErrnoText is the text for an error, as ": message".
func ErrnoText(err error) string {
    if err == nil {
        return ""
    }
    var en syscall.Errno
    if errors.As(err, &en) {
        return ": " + errStr(en)
    }
    return ": " + err.Error()
}

// errStr is the C library's text for an errno (as sys_errstr gives it).
func errStr(e syscall.Errno) string {
    s := e.Error()
    if s == "" {
        return s
    }
    return strings.ToUpper(s[:1]) + s[1:]
}

// copyFile copies file a to b (a backup): through a new file beside b,
// on disk before it is renamed to b, with a's permissions and times.
func copyFile(a, b string) bool {
    in, err := os.Open(a)
    if err != nil {
        return false
    }
    defer in.Close()
    out, tmp, err := createBeside(b, 0600) // (the file's mode given at the end)
    if err != nil {
        return false
    }
    _, err = io.Copy(out, in)
    if err == nil {
        err = out.Sync()
    }
    if e := out.Close(); err == nil {
        err = e
    }
    if err == nil {
        if fi, e := in.Stat(); e == nil {
            os.Chmod(tmp, fi.Mode().Perm()) // (not setuid or setgid: a copy)
            os.Chtimes(tmp, fi.ModTime(), fi.ModTime())
        }
        err = os.Rename(tmp, b)
    }
    if err != nil {
        os.Remove(tmp)
        return false
    }
    syncDir(b)
    return true
}

// modeBits is the permission bits of a mode, with setuid, setgid and
// sticky.
func modeBits(m os.FileMode) os.FileMode {
    n := m.Perm()
    if m&os.ModeSetuid != 0 {
        n |= os.ModeSetuid
    }
    if m&os.ModeSetgid != 0 {
        n |= os.ModeSetgid
    }
    if m&os.ModeSticky != 0 {
        n |= os.ModeSticky
    }
    return n
}

// noteDiskState remembers the file's time and size as read.
func noteDiskState(v *View) {
    if st, ok := ReadFileStat(v.Fname); ok {
        v.Fd.diskMtime = st.MtimeNs
        v.Fd.diskSize = st.Size
        v.Fd.diskKnown = true
    }
}

// DirPart is the directory part of a path, with its final "/".
func DirPart(p string) string {
    k := strings.LastIndexByte(p, '/')
    if k < 0 {
        return ""
    }
    return p[:k+1]
}

// BasePart is the file name part of a path.
func BasePart(p string) string { return p[len(DirPart(p)):] }
