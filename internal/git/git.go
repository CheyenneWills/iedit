// Git: markers beside changed lines, blame, and the IGIT command (not
// GIT: that name is left for a macro of one's own).
//
// With SET IGIT ON (OFF by default, since it runs git) the
// column between the prefix area and the text shows how each line differs
// from the file as git has it -- in HEAD, or with SET IGIT ON INDEX in the
// index.  IGIT BLAME ON shows, on the first message line while no message
// is there, who last changed the current line.
//
//	IGIT [STATUS] | NEXT | PREV | DIFF | REVERT | REFRESH | BLAME [ON|OFF] |
//	    ON | OFF
//
// Author: Cheyenne Wills (AI assisted by Claude)

package git

import (
    "bytes"
    "context"
    "os"
    "os/exec"
    "slices"
    "strconv"
    "strings"
    "syscall"
    "time"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

const DIFF_MAX = 2000

// Wait is how long a git command may take.
var Wait = 30 * time.Second

// Lines runs git in directory dir with arguments args (and stdin, if
// not "", as its standard input), and returns its output lines and exit
// status; with errors, what it writes on its standard error too.  It is
// run directly, not through a shell, so nothing needs quoting -- in a
// process group of its own, never asking at the terminal, and stopped
// (failing) if it takes longer than gitWait: the editor waits for it.
func Lines(dir, stdin string, errors bool, args ...string) ([]string, int, bool) {
    ctx, cancel := context.WithTimeout(context.Background(), Wait)
    defer cancel()
    c := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
    c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
    c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
    c.WaitDelay = time.Second
    c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
    if stdin != "" {
        c.Stdin = strings.NewReader(stdin)
    }
    // (its standard error only when it fails: a warning on a command that
    // worked is not its output)
    var out, errs bytes.Buffer
    c.Stdout = &out
    c.Stderr = &errs
    rc := 0
    if err := c.Run(); err != nil {
        ee, ok := err.(*exec.ExitError)
        if !ok || ctx.Err() != nil {
            return nil, 0, false
        }
        rc = ee.ExitCode()
    }
    s := out.String()
    if errors && rc != 0 {
        s = errs.String() + s
    }
    var lines []string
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
    }
    return lines, rc, true
}

// SetGit: IGIT ON [HEAD|INDEX] | OFF.
func SetGit(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    switch utils.Upper(w[0]) {
    case "OFF":
        if len(w) > 1 {
            return editor.BadOperand(v, w[1])
        }
        v.Git = ""
        v.Fd.Git = nil
        return editor.Succeed()
    case "ON":
        rev := ""
        switch {
        case len(w) == 1:
            rev = "HEAD"
        case len(w) == 2 && utils.Abbrev(w[1], "HEAD", 1):
            rev = "HEAD"
        case len(w) == 2 && utils.Abbrev(w[1], "INDEX", 1):
            rev = "INDEX"
        case len(w) > 2:
            return editor.BadOperand(v, strings.Join(w[2:], " "))
        default:
            return editor.BadOperand(v, w[1])
        }
        v.Git = rev
        v.Fd.Git = nil
        return editor.Succeed()
    }
    return editor.BadOperand(v, s)
}

func QGit(v *editor.View, a string) (*editor.QRes, bool) {
    r := v.Git
    if r == "" {
        r = "HEAD"
    }
    return editor.Qr("IGIT", editor.OnOff(v.Git != ""), r, "BLAME", editor.OnOff(v.Gitblame))
}

// gitUpdate brings view v's git information up to date.
func gitUpdate(v *editor.View) (*editor.GitInfo, bool) {
    if v.Git == "" || v.Fd.Memory {
        return nil, false
    }
    g := v.Fd.Git
    if g == nil || g.Rev != v.Git || (g.HasDir && gitStamp(g.Gitdir) != g.Stamp) {
        g = Read(v)
        v.Fd.Git = g
    }
    if g.Dirty && g.State == "OK" {
        Diff(v, g)
    }
    return g, true
}

// BranchShown is what the status row shows of view v's git branch:
// the branch's name, or the commit checked out ("(1a2b3c4)") when HEAD
// is detached; "" with SET IGIT OFF, or not in a repository.
func BranchShown(v *editor.View) string {
    g, ok := gitUpdate(v)
    if !ok || !g.HasDir || g.Branch == "?" {
        return ""
    }
    if g.Branch == "HEAD" && g.Head != "" {
        return "(" + g.Head + ")"
    }
    return g.Branch
}

// gitStamp is when the repository changed.
func gitStamp(gitdir string) string {
    s := ""
    for _, f := range []string{"/logs/HEAD", "/index", "/HEAD"} {
        if st, ok := editor.ReadFileStat(gitdir + f); ok {
            s += strconv.FormatInt(st.MtimeNs, 10) + "." + utils.Itoa(int(st.Size))
        }
        s += ","
    }
    return s
}

// Read reads git's information for view v's file.
func Read(v *editor.View) *editor.GitInfo {
    g := &editor.GitInfo{State: "NOREPO", Rev: v.Git, Dirty: true, Marks: map[int]string{}}
    path := editor.Canonical(v.Fname)
    dir := editor.DirPart(path)
    if dir == "" {
        dir = "./"
    }
    r, rc, ok := Lines(dir, "", true, "rev-parse", "--absolute-git-dir", "--abbrev-ref", "HEAD")
    if !ok {
        g.Why = "git could not be run"
        return g
    }
    if rc != 0 {
        // (a repository with no commits yet: HEAD is its branch's name
        // only)
        if d, rc2, ok := Lines(dir, "", false, "rev-parse", "--absolute-git-dir"); ok && rc2 == 0 && len(d) > 0 {
            b, _, _ := Lines(dir, "", false, "symbolic-ref", "--short", "-q", "HEAD")
            r, rc = append(d[:1:1], b...), 0
        }
    }
    if rc != 0 {
        if len(r) > 0 {
            g.Why = r[0]
        } else {
            g.Why = "not in a git repository"
        }
        return g
    }
    if len(r) > 0 {
        g.Gitdir = r[0]
        g.HasDir = true
    }
    g.Branch = "?"
    if len(r) > 1 {
        g.Branch = r[1]
    }
    if g.Branch == "HEAD" {
        if h, rc, ok := Lines(dir, "", false, "rev-parse", "--short", "HEAD"); ok && rc == 0 && len(h) > 0 {
            g.Head = h[0]
        }
    }
    g.Stamp = gitStamp(g.Gitdir)
    p := "HEAD"
    if v.Git == "INDEX" {
        p = ""
    }
    r, rc, ok = Lines(dir, "", true, "show", p+":./"+editor.BasePart(path))
    if !ok {
        g.Why = "git could not be run"
        return g
    }
    if rc != 0 {
        g.State = "NOBASE"
        if len(r) > 0 {
            g.Why = r[0]
        } else {
            g.Why = "not in " + v.Git
        }
        return g
    }
    g.State = "OK"
    // (lines ended in CR LF, as the file's are read: the CR is not the
    // line's)
    if v.Fd.Eol == "\r\n" {
        for i, x := range r {
            r[i] = strings.TrimSuffix(x, "\r")
        }
    }
    g.Base = r
    return g
}

// Changed: the file has changed: the markers must be worked out
// again.
func Changed(v *editor.View) {
    if v.Fd.Git != nil {
        v.Fd.Git.Dirty = true
    }
}

// Comparing

// Diff works out the hunks and markers of g for view v's lines.
func Diff(v *editor.View, g *editor.GitInfo) {
    a := g.Base
    cur := v.Fd.Lines
    n, m := len(a), len(cur)
    lo := 0
    for lo < n && lo < m && a[lo] == editor.RawText(v, cur[lo].Text) {
        lo++
    }
    hia, hib := n, m
    for hia > lo && hib > lo && a[hia-1] == editor.RawText(v, cur[hib-1].Text) {
        hia--
        hib--
    }
    var b []string
    for k := lo + 1; k <= hib; k++ {
        b = append(b, editor.RawText(v, cur[k-1].Text))
    }
    g.Hunks = nil
    for _, h := range diffLines(a[lo:hia], b) {
        g.Hunks = append(g.Hunks, [4]int{h[2] + lo, h[3], h[0] + lo, h[1]})
    }
    g.Marks = map[int]string{}
    for _, h := range g.Hunks {
        if h[3] == 0 {
            for k := h[0]; k <= h[0]+h[1]-1; k++ {
                g.Marks[k] = "A"
            }
        } else if h[1] == 0 {
            g.Marks[h[0]] = "D"
        } else {
            for k := h[0]; k <= h[0]+h[1]-1; k++ {
                g.Marks[k] = "M"
            }
        }
    }
    g.Dirty = false
}

// diffLines is the differences between lists of strings a and b as [a1,
// an, b1, bn].  Myers' O(ND) algorithm.
func diffLines(a, b []string) [][4]int {
    n, m := len(a), len(b)
    if n == 0 && m == 0 {
        return nil
    }
    if n == 0 || m == 0 {
        return [][4]int{{1, n, 1, m}}
    }
    // (flat slices, k at k+off: a map copied at every step, and edits
    // put in front one at a time, made a large diff slow)
    dmax := utils.Imin(DIFF_MAX, n+m)
    off := dmax + 1
    vk := make([]int, 2*dmax+3)
    var trace [][]int // trace[d] is vk for k = -d..d after step d, at k+d
    d := -1
    found := false
    for !found {
        d++
        if d > DIFF_MAX {
            return [][4]int{{1, n, 1, m}}
        }
        for k := -d; k <= d; k += 2 {
            var x int
            if k == -d || (k != d && vk[off+k-1] < vk[off+k+1]) {
                x = vk[off+k+1]
            } else {
                x = vk[off+k-1] + 1
            }
            y := x - k
            for x < n && y < m && a[x] == b[y] {
                x++
                y++
            }
            vk[off+k] = x
            if x >= n && y >= m {
                found = true
                break
            }
        }
        if found {
            break
        }
        trace = append(trace, append([]int(nil), vk[off-d:off+d+1]...))
    }
    type edit struct {
        kind   string
        px, py int
    }
    var edits []edit
    x, y := n, m
    for dd := d; dd >= 1; dd-- {
        snap := trace[dd-1]
        at := func(k int) int { return snap[k+dd-1] } // (k = -(dd-1)..dd-1)
        k := x - y
        var pk int
        if k == -dd || (k != dd && at(k-1) < at(k+1)) {
            pk = k + 1
        } else {
            pk = k - 1
        }
        px := at(pk)
        py := px - pk
        if pk == k+1 {
            edits = append(edits, edit{"I", px, py})
        } else {
            edits = append(edits, edit{"D", px, py})
        }
        x, y = px, py
    }
    slices.Reverse(edits)
    var out [][4]int
    var h *[4]int
    for _, e := range edits {
        if h != nil && e.px == h[0]-1+h[1] && e.py == h[2]-1+h[3] {
            if e.kind == "D" {
                h[1]++
            } else {
                h[3]++
            }
        } else {
            if h != nil {
                out = append(out, *h)
            }
            h = &[4]int{e.px + 1, 0, e.py + 1, 0}
            if e.kind == "D" {
                h[1] = 1
            } else {
                h[3] = 1
            }
        }
    }
    if h != nil {
        out = append(out, *h)
    }
    return out
}

// Display

// Marker is the glyph and color area of the marker for line l.
func Marker(v *editor.View, l int) (string, string, bool) {
    g, ok := gitUpdate(v)
    if !ok {
        return "", "", false
    }
    switch g.Marks[l] {
    case "A":
        return "\xE2\x94\x82", "GITADD", true
    case "M":
        return "\xE2\x94\x82", "GITCHANGE", true
    case "D":
        return "\xE2\x96\x94", "GITDELETE", true
    }
    return "", "", false
}

// Blame

// BlameText is the blame text for view v's current line.
func BlameText(v *editor.View) (string, bool) { return BlameLine(v, v.Cur) }

// BlameOn: is IGIT BLAME shown for view v (on, and git has the file)?
func BlameOn(v *editor.View) bool {
    if !v.Gitblame {
        return false
    }
    g, ok := gitUpdate(v)
    return ok && g.State == "OK"
}

// BlameLine is who last changed line ln of view v's file.
func BlameLine(v *editor.View, ln int) (string, bool) {
    if !v.Gitblame || !(1 <= ln && ln <= v.Nl()) {
        return "", false
    }
    g, ok := gitUpdate(v)
    if !ok || g.State != "OK" {
        return "", false
    }
    l, ok := gitBaseLine(g, ln)
    if !ok {
        return "Not committed yet", true
    }
    if !g.BlameOK {
        g.Blame = gitReadBlame(v, g)
        g.BlameOK = true
    }
    if l < 1 || l > len(g.Blame) || g.Blame[l-1] == "" {
        return "", false
    }
    if t, ok := g.Commits[g.Blame[l-1]]; ok {
        return t, true
    }
    return "Not committed yet", true
}

// BlameHook: with IGIT BLAME ON, the blame row shows the blame of the
// line the cursor is on -- its text or its prefix area -- else the
// current line's (a hook run as the cursor moves, as bracketHook is).
func BlameHook() {
    cur := 0
    var at *editor.Field
    if i := screen.Curfield(); i > 0 {
        at = editor.Scr.Fields[i-1]
    }
    if at != nil {
        cur = at.Scr
    }
    for _, b := range editor.Scr.Fields {
        if b.Id.Kind != editor.FkBlame || b.Blames == nil || (cur != 0 && b.Scr != cur) {
            continue
        }
        t := b.BlameDef
        if at != nil && (at.Id.Kind == editor.FkData || at.Id.Kind == editor.FkPrefix) {
            if x, ok := b.Blames[at.Id.L]; ok {
                t = x
            }
        }
        b.Text = utils.Left(t, b.Len)
    }
}

// gitBaseLine is the line of git's copy that line l of the file is.
func gitBaseLine(g *editor.GitInfo, l int) (int, bool) {
    d := 0
    for _, h := range g.Hunks {
        if l < h[0] {
            break
        }
        if l < h[0]+h[1] {
            return 0, false
        }
        d += h[3] - h[1]
    }
    return l + d, true
}

// gitReadBlame reads git blame for git's copy of view v's file.
func gitReadBlame(v *editor.View, g *editor.GitInfo) []string {
    path := editor.Canonical(v.Fname)
    dir := editor.DirPart(path)
    if dir == "" {
        dir = "./"
    }
    // (git's index copy goes in on standard input: --contents -)
    args := []string{"blame", "--porcelain"}
    stdin := ""
    if g.Rev == "INDEX" {
        args = append(args, "--contents", "-")
        // (an empty file is no lines, not one empty one)
        if len(g.Base) > 0 {
            stdin = strings.Join(g.Base, "\n") + "\n"
        }
    } else {
        args = append(args, "HEAD")
    }
    r, rc, ok := Lines(dir, stdin, false, append(args, "--", editor.BasePart(path))...)
    blame := []string{}
    g.Commits = map[string]string{}
    if !ok || rc != 0 {
        return blame
    }
    info := map[string]map[string]string{}
    c := ""
    final := 0
    hasFinal := false
    hexd := utils.CsDigits.Union(utils.Cs("abcdef"))
    for _, l := range r {
        if strings.HasPrefix(l, "\t") {
            if hasFinal && final >= 1 && final <= len(blame) {
                blame[final-1] = c
            }
            continue
        }
        sc := utils.Scan(l)
        // (a commit's hash: 40 digits, or 64 in a SHA-256 repository)
        if x, ok := sc.Many(hexd); ok && (len(x) == 40 || len(x) == 64) && sc.Match(" ") {
            c = x
            sc.Many(utils.CsDigits)
            sc.Match(" ")
            d, _ := sc.Many(utils.CsDigits)
            final, hasFinal = utils.Integer(d)
            for len(blame) < final {
                blame = append(blame, "")
            }
            if info[c] == nil {
                info[c] = map[string]string{}
            }
        } else {
            sc = utils.Scan(l)
            if k, ok := sc.Upto(utils.CsBlank); ok {
                sc.Move(1)
                if info[c] == nil {
                    info[c] = map[string]string{}
                }
                if _, there := info[c][k]; !there {
                    info[c][k] = sc.TabEnd()
                }
            }
        }
    }
    for c, in := range info {
        if strings.Trim(c, "0") == "" {
            g.Commits[c] = "Not committed yet"
            continue
        }
        au, ok := in["author"]
        if !ok {
            au = "?"
        }
        g.Commits[c] = utils.Sub(c, 1, 9) + " " + au + " " + EpochDate(in["author-time"], in["author-tz"]) +
            " " + in["summary"]
    }
    return blame
}

// EpochDate is the date (yyyy-mm-dd) of Unix time ts in time zone tz
// (+hhmm or -hhmm, as git gives it).
func EpochDate(ts, tz string) string {
    t, ok := utils.Integer(ts)
    if !ok {
        return ""
    }
    off := 0
    if len(tz) >= 5 && (tz[0] == '+' || tz[0] == '-') {
        h, ok1 := utils.Integer(tz[1:3])
        m, ok2 := utils.Integer(tz[3:5])
        if ok1 && ok2 {
            off = (h*60 + m) * 60
        }
        if tz[0] == '-' {
            off = -off
        }
    }
    return time.Unix(int64(t), 0).In(time.FixedZone(tz, off)).Format("2006-01-02")
}

// The IGIT command

// CmdGit: IGIT [STATUS]|NEXT|PREV|DIFF|REVERT|REFRESH|BLAME [ON|OFF]|ON|OFF
// -- git's view of the file being edited.
func CmdGit(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    a := "STATUS"
    if len(w) > 0 {
        a = utils.Upper(w[0])
    }
    if a == "ON" || a == "OFF" {
        return SetGit(v, s)
    }
    if utils.Abbrev(a, "BLAME", 1) {
        x := ""
        if len(w) > 1 {
            x = utils.Upper(w[1])
        }
        switch x {
        case "ON":
            v.Gitblame = true
        case "OFF":
            v.Gitblame = false
        case "":
            v.Gitblame = !v.Gitblame
        default:
            return editor.BadOperand(v, w[1])
        }
        if len(w) > 2 {
            return editor.BadOperand(v, w[2])
        }
        if v.Gitblame && v.Git == "" {
            editor.Msg(v, "IGIT BLAME shows only with SET IGIT ON")
        }
        return editor.Succeed()
    }
    if v.Git == "" {
        return editor.Emsg(v, "IGIT is OFF (SET IGIT ON)")
    }
    // (a file only in memory is in no repository: there is nothing git
    // knows of it)
    if v.Fd.Memory {
        return editor.Emsg(v, "IGIT: this file is only in memory")
    }
    if utils.Abbrev(a, "REFRESH", 3) {
        v.Fd.Git = nil
        gitUpdate(v)
        return gitStatus(v)
    }
    g, _ := gitUpdate(v)
    if utils.Abbrev(a, "STATUS", 1) {
        return gitStatus(v)
    }
    if g.State != "OK" {
        if g.Why != "" {
            return editor.EmsgUTF8(v, "IGIT: "+g.Why)
        }
        return editor.Emsg(v, g.State)
    }
    if utils.Abbrev(a, "NEXT", 1) {
        return Goto(v, g, 1)
    }
    if utils.Abbrev(a, "PREV", 1) || utils.Abbrev(a, "PREVIOUS", 1) {
        return Goto(v, g, -1)
    }
    if utils.Abbrev(a, "DIFF", 1) {
        return gitShow(v, g)
    }
    if utils.Abbrev(a, "REVERT", 3) {
        return gitRevert(v, g)
    }
    return editor.BadOperand(v, s)
}

// gitStatus: IGIT STATUS.
func gitStatus(v *editor.View) (string, bool) {
    g, _ := gitUpdate(v)
    if g.State != "OK" {
        w := g.Why
        if w == "" {
            w = g.State
        }
        editor.MsgUTF8(v, "IGIT: "+w)
        return editor.Succeed()
    }
    add, chg, del := 0, 0, 0
    for _, h := range g.Hunks {
        if h[3] == 0 {
            add += h[1]
        } else if h[1] == 0 {
            del += h[3]
        } else {
            chg += h[1]
            del += utils.Imax(0, h[3]-h[1])
        }
    }
    editor.MsgUTF8(v, "IGIT branch "+g.Branch+" (against "+g.Rev+"): "+utils.Itoa(len(g.Hunks))+" change(s); "+
        utils.Itoa(add)+" added, "+utils.Itoa(chg)+" changed, "+utils.Itoa(del)+" deleted")
    return editor.Succeed()
}

// gitHunkAt is the hunk at line l.
func gitHunkAt(g *editor.GitInfo, l int) ([4]int, bool) {
    for _, h := range g.Hunks {
        if h[0] <= l && l < h[0]+utils.Imax(h[1], 1) {
            return h, true
        }
    }
    return [4]int{}, false
}

// gitHunkShown is the first line of hunk h in the scope (with SCOPE
// DISPLAY, one shown), or -1 if none is.
func gitHunkShown(v *editor.View, h [4]int) int {
    for l := h[0]; l < h[0]+utils.Imax(h[1], 1) && l <= editor.Eofl(v); l++ {
        if editor.InScope(v, l) || l == editor.Eofl(v) {
            return l
        }
    }
    return -1
}

// Goto: IGIT NEXT and PREV, to the next or previous hunk in the
// scope.
func Goto(v *editor.View, g *editor.GitInfo, dir int) (string, bool) {
    l := -1
    if dir > 0 {
        for _, h := range g.Hunks {
            if s := gitHunkShown(v, h); h[0] > v.Cur && s > v.Cur {
                l = s
                break
            }
        }
    } else {
        for _, h := range g.Hunks {
            if s := gitHunkShown(v, h); h[0] < v.Cur && s >= 0 && s < v.Cur {
                l = s
            }
        }
    }
    if l < 0 {
        return editor.Emsg(v, "No more changes")
    }
    v.Cur = utils.Imin(l, editor.Eofl(v))
    return editor.Succeed()
}

// gitShow: IGIT DIFF.
func gitShow(v *editor.View, g *editor.GitInfo) (string, bool) {
    h, ok := gitHunkAt(g, v.Cur)
    if !ok {
        return editor.Emsg(v, "No change at the current line")
    }
    editor.Msg(v, "@@ -"+utils.Itoa(h[2])+","+utils.Itoa(h[3])+" +"+utils.Itoa(h[0])+","+utils.Itoa(h[1])+" @@")
    for k := h[2]; k <= h[2]+h[3]-1; k++ {
        if k >= 1 && k <= len(g.Base) {
            s := g.Base[k-1]
            editor.Msg(v, "-"+editor.TabExpand(v, editor.DecodeOr(v.Codec, s)))
        }
    }
    for k := h[0]; k <= h[0]+h[1]-1; k++ {
        if k >= 1 && k <= v.Nl() {
            editor.Msg(v, "+"+v.Lt(k))
        }
    }
    return editor.Succeed()
}

// gitRevert: IGIT REVERT.
func gitRevert(v *editor.View, g *editor.GitInfo) (string, bool) {
    h, ok := gitHunkAt(g, v.Cur)
    if !ok {
        return editor.Emsg(v, "No change at the current line")
    }
    var nw []string
    for k := h[2]; k <= h[2]+h[3]-1; k++ {
        if k >= 1 && k <= len(g.Base) {
            nw = append(nw, editor.DecodeOr(v.Codec, g.Base[k-1]))
        }
    }
    editor.DeleteLines(v, h[0], h[1])
    editor.InsertLines(v, h[0]-1, nw, nil)
    v.Fd.Alt++
    v.Cur = utils.Imin(h[0], editor.Eofl(v))
    editor.Msg(v, "Replaced "+utils.Itoa(h[1])+" line(s) with "+utils.Itoa(h[3])+" from "+g.Rev)
    return editor.Succeed()
}

func init() { screen.GitBlameLine = BlameLine }

func init() { screen.GitBlameOn = BlameOn }

func init() { screen.GitBlameText = BlameText }

func init() { screen.GitBranchShown = BranchShown }

func init() { editor.GitChanged = Changed }

func init() { screen.GitMarker = Marker }
