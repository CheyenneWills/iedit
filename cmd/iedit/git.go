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

package main

import (
    "bytes"
    "os/exec"
    "slices"
    "strconv"
    "strings"
    "time"
)

const DIFF_MAX = 2000

// GitInfo is git's copy of a file and the markers.
type GitInfo struct {
    state   string // "OK", "NOREPO" or "NOBASE"
    why     string
    rev     string
    gitdir  string
    hasDir  bool
    branch  string
    head    string // the commit checked out, short, when HEAD is detached
    stamp   string
    base    []string
    dirty   bool
    hunks   [][4]int // [b1, bn, a1, an]
    marks   map[int]string
    blame   []string // commit of each line of git's copy ("" none); nil: not read
    blameOK bool
    commits map[string]string
}

// gitLines runs git in directory dir with arguments args (and stdin, if
// not "", as its standard input), and returns its output lines and exit
// status; with errors, what it writes on its standard error too.  It is
// run directly, not through a shell, so nothing needs quoting.
func gitLines(dir, stdin string, errors bool, args ...string) ([]string, int, bool) {
    c := exec.Command("git", append([]string{"-C", dir}, args...)...)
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
        if !ok {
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

// setGit: IGIT ON [HEAD|INDEX] | OFF.
func setGit(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    switch upper(w[0]) {
    case "OFF":
        if len(w) > 1 {
            return badOperand(v, w[1])
        }
        v.git = ""
        v.fd.git = nil
        return succeed()
    case "ON":
        rev := ""
        switch {
        case len(w) == 1:
            rev = "HEAD"
        case len(w) == 2 && abbrev(w[1], "HEAD", 1):
            rev = "HEAD"
        case len(w) == 2 && abbrev(w[1], "INDEX", 1):
            rev = "INDEX"
        case len(w) > 2:
            return badOperand(v, strings.Join(w[2:], " "))
        default:
            return badOperand(v, w[1])
        }
        v.git = rev
        v.fd.git = nil
        return succeed()
    }
    return badOperand(v, s)
}

func qGit(v *View, a string) (*QRes, bool) {
    r := v.git
    if r == "" {
        r = "HEAD"
    }
    return qr("IGIT", onOff(v.git != ""), r, "BLAME", onOff(v.gitblame))
}

// gitUpdate brings view v's git information up to date.
func gitUpdate(v *View) (*GitInfo, bool) {
    if v.git == "" || v.fd.memory {
        return nil, false
    }
    g := v.fd.git
    if g == nil || g.rev != v.git || (g.hasDir && gitStamp(g.gitdir) != g.stamp) {
        g = gitRead(v)
        v.fd.git = g
    }
    if g.dirty && g.state == "OK" {
        gitDiff(v, g)
    }
    return g, true
}

// gitBranchShown is what the status row shows of view v's git branch:
// the branch's name, or the commit checked out ("(1a2b3c4)") when HEAD
// is detached; "" with SET IGIT OFF, or not in a repository.
func gitBranchShown(v *View) string {
    g, ok := gitUpdate(v)
    if !ok || !g.hasDir || g.branch == "?" {
        return ""
    }
    if g.branch == "HEAD" && g.head != "" {
        return "(" + g.head + ")"
    }
    return g.branch
}

// gitStamp is when the repository changed.
func gitStamp(gitdir string) string {
    s := ""
    for _, f := range []string{"/logs/HEAD", "/index", "/HEAD"} {
        if st, ok := fileStat(gitdir + f); ok {
            s += strconv.FormatInt(st.mtimeNs, 10) + "." + itoa(int(st.size))
        }
        s += ","
    }
    return s
}

// gitRead reads git's information for view v's file.
func gitRead(v *View) *GitInfo {
    g := &GitInfo{state: "NOREPO", rev: v.git, dirty: true, marks: map[int]string{}}
    path := canonical(v.fname)
    dir := dirPart(path)
    if dir == "" {
        dir = "./"
    }
    r, rc, ok := gitLines(dir, "", true, "rev-parse", "--absolute-git-dir", "--abbrev-ref", "HEAD")
    if !ok {
        g.why = "git could not be run"
        return g
    }
    if rc != 0 {
        // (a repository with no commits yet: HEAD is its branch's name
        // only)
        if d, rc2, ok := gitLines(dir, "", false, "rev-parse", "--absolute-git-dir"); ok && rc2 == 0 && len(d) > 0 {
            b, _, _ := gitLines(dir, "", false, "symbolic-ref", "--short", "-q", "HEAD")
            r, rc = append(d[:1:1], b...), 0
        }
    }
    if rc != 0 {
        if len(r) > 0 {
            g.why = r[0]
        } else {
            g.why = "not in a git repository"
        }
        return g
    }
    if len(r) > 0 {
        g.gitdir = r[0]
        g.hasDir = true
    }
    g.branch = "?"
    if len(r) > 1 {
        g.branch = r[1]
    }
    if g.branch == "HEAD" {
        if h, rc, ok := gitLines(dir, "", false, "rev-parse", "--short", "HEAD"); ok && rc == 0 && len(h) > 0 {
            g.head = h[0]
        }
    }
    g.stamp = gitStamp(g.gitdir)
    p := "HEAD"
    if v.git == "INDEX" {
        p = ""
    }
    r, rc, ok = gitLines(dir, "", true, "show", p+":./"+basePart(path))
    if !ok {
        g.why = "git could not be run"
        return g
    }
    if rc != 0 {
        g.state = "NOBASE"
        if len(r) > 0 {
            g.why = r[0]
        } else {
            g.why = "not in " + v.git
        }
        return g
    }
    g.state = "OK"
    // (lines ended in CR LF, as the file's are read: the CR is not the
    // line's)
    if v.fd.eol == "\r\n" {
        for i, x := range r {
            r[i] = strings.TrimSuffix(x, "\r")
        }
    }
    g.base = r
    return g
}

// gitChanged: the file has changed: the markers must be worked out
// again.
func gitChanged(v *View) {
    if v.fd.git != nil {
        v.fd.git.dirty = true
    }
}

// Comparing

// gitDiff works out the hunks and markers of g for view v's lines.
func gitDiff(v *View, g *GitInfo) {
    a := g.base
    cur := v.fd.lines
    n, m := len(a), len(cur)
    lo := 0
    for lo < n && lo < m && a[lo] == rawText(v, cur[lo].text) {
        lo++
    }
    hia, hib := n, m
    for hia > lo && hib > lo && a[hia-1] == rawText(v, cur[hib-1].text) {
        hia--
        hib--
    }
    var b []string
    for k := lo + 1; k <= hib; k++ {
        b = append(b, rawText(v, cur[k-1].text))
    }
    g.hunks = nil
    for _, h := range diffLines(a[lo:hia], b) {
        g.hunks = append(g.hunks, [4]int{h[2] + lo, h[3], h[0] + lo, h[1]})
    }
    g.marks = map[int]string{}
    for _, h := range g.hunks {
        if h[3] == 0 {
            for k := h[0]; k <= h[0]+h[1]-1; k++ {
                g.marks[k] = "A"
            }
        } else if h[1] == 0 {
            g.marks[h[0]] = "D"
        } else {
            for k := h[0]; k <= h[0]+h[1]-1; k++ {
                g.marks[k] = "M"
            }
        }
    }
    g.dirty = false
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
    dmax := imin(DIFF_MAX, n+m)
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

// gitMarker is the glyph and color area of the marker for line l.
func gitMarker(v *View, l int) (string, string, bool) {
    g, ok := gitUpdate(v)
    if !ok {
        return "", "", false
    }
    switch g.marks[l] {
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

// gitBlameText is the blame text for view v's current line.
func gitBlameText(v *View) (string, bool) { return gitBlameLine(v, v.cur) }

// gitBlameOn: is IGIT BLAME shown for view v (on, and git has the file)?
func gitBlameOn(v *View) bool {
    if !v.gitblame {
        return false
    }
    g, ok := gitUpdate(v)
    return ok && g.state == "OK"
}

// gitBlameLine is who last changed line ln of view v's file.
func gitBlameLine(v *View, ln int) (string, bool) {
    if !v.gitblame || !(1 <= ln && ln <= v.nl()) {
        return "", false
    }
    g, ok := gitUpdate(v)
    if !ok || g.state != "OK" {
        return "", false
    }
    l, ok := gitBaseLine(g, ln)
    if !ok {
        return "Not committed yet", true
    }
    if !g.blameOK {
        g.blame = gitReadBlame(v, g)
        g.blameOK = true
    }
    if l < 1 || l > len(g.blame) || g.blame[l-1] == "" {
        return "", false
    }
    if t, ok := g.commits[g.blame[l-1]]; ok {
        return t, true
    }
    return "Not committed yet", true
}

// blameHook: with IGIT BLAME ON, the blame row shows the blame of the
// line the cursor is on -- its text or its prefix area -- else the
// current line's (a hook run as the cursor moves, as bracketHook is).
func blameHook() {
    cur := 0
    var at *Field
    if i := scrCurfield(); i > 0 {
        at = scr.fields[i-1]
    }
    if at != nil {
        cur = at.scr
    }
    for _, b := range scr.fields {
        if b.id.kind != fkBlame || b.blames == nil || (cur != 0 && b.scr != cur) {
            continue
        }
        t := b.blameDef
        if at != nil && (at.id.kind == fkData || at.id.kind == fkPrefix) {
            if x, ok := b.blames[at.id.l]; ok {
                t = x
            }
        }
        b.text = left(t, b.len)
    }
}

// gitBaseLine is the line of git's copy that line l of the file is.
func gitBaseLine(g *GitInfo, l int) (int, bool) {
    d := 0
    for _, h := range g.hunks {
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
func gitReadBlame(v *View, g *GitInfo) []string {
    path := canonical(v.fname)
    dir := dirPart(path)
    if dir == "" {
        dir = "./"
    }
    // (git's index copy goes in on standard input: --contents -)
    args := []string{"blame", "--porcelain"}
    stdin := ""
    if g.rev == "INDEX" {
        args = append(args, "--contents", "-")
        stdin = strings.Join(g.base, "\n") + "\n"
    } else {
        args = append(args, "HEAD")
    }
    r, rc, ok := gitLines(dir, stdin, false, append(args, "--", basePart(path))...)
    blame := []string{}
    g.commits = map[string]string{}
    if !ok || rc != 0 {
        return blame
    }
    info := map[string]map[string]string{}
    c := ""
    final := 0
    hasFinal := false
    hexd := csDigits.Union(cs("abcdef"))
    for _, l := range r {
        if strings.HasPrefix(l, "\t") {
            if hasFinal && final >= 1 && final <= len(blame) {
                blame[final-1] = c
            }
            continue
        }
        sc := scan(l)
        // (a commit's hash: 40 digits, or 64 in a SHA-256 repository)
        if x, ok := sc.Many(hexd); ok && (len(x) == 40 || len(x) == 64) && sc.Match(" ") {
            c = x
            sc.Many(csDigits)
            sc.Match(" ")
            d, _ := sc.Many(csDigits)
            final, hasFinal = integer(d)
            for len(blame) < final {
                blame = append(blame, "")
            }
            if info[c] == nil {
                info[c] = map[string]string{}
            }
        } else {
            sc = scan(l)
            if k, ok := sc.Upto(csBlank); ok {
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
            g.commits[c] = "Not committed yet"
            continue
        }
        au, ok := in["author"]
        if !ok {
            au = "?"
        }
        g.commits[c] = sub(c, 1, 9) + " " + au + " " + epochDate(in["author-time"], in["author-tz"]) +
            " " + in["summary"]
    }
    return blame
}

// epochDate is the date (yyyy-mm-dd) of Unix time ts in time zone tz
// (+hhmm or -hhmm, as git gives it).
func epochDate(ts, tz string) string {
    t, ok := integer(ts)
    if !ok {
        return ""
    }
    off := 0
    if len(tz) >= 5 && (tz[0] == '+' || tz[0] == '-') {
        h, ok1 := integer(tz[1:3])
        m, ok2 := integer(tz[3:5])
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

// cmdGit: IGIT [STATUS]|NEXT|PREV|DIFF|REVERT|REFRESH|BLAME [ON|OFF]|ON|OFF
// -- git's view of the file being edited.
func cmdGit(v *View, s string) (string, bool) {
    w := wordList(s)
    a := "STATUS"
    if len(w) > 0 {
        a = upper(w[0])
    }
    if a == "ON" || a == "OFF" {
        return setGit(v, s)
    }
    if abbrev(a, "BLAME", 1) {
        x := ""
        if len(w) > 1 {
            x = upper(w[1])
        }
        switch x {
        case "ON":
            v.gitblame = true
        case "OFF":
            v.gitblame = false
        case "":
            v.gitblame = !v.gitblame
        default:
            return badOperand(v, w[1])
        }
        if len(w) > 2 {
            return badOperand(v, w[2])
        }
        if v.gitblame && v.git == "" {
            msg(v, "IGIT BLAME shows only with SET IGIT ON")
        }
        return succeed()
    }
    if v.git == "" {
        return emsg(v, "IGIT is OFF (SET IGIT ON)")
    }
    // (a file only in memory is in no repository: there is nothing git
    // knows of it)
    if v.fd.memory {
        return emsg(v, "IGIT: this file is only in memory")
    }
    if abbrev(a, "REFRESH", 3) {
        v.fd.git = nil
        gitUpdate(v)
        return gitStatus(v)
    }
    g, _ := gitUpdate(v)
    if abbrev(a, "STATUS", 1) {
        return gitStatus(v)
    }
    if g.state != "OK" {
        if g.why != "" {
            return emsgUTF8(v, "IGIT: "+g.why)
        }
        return emsg(v, g.state)
    }
    if abbrev(a, "NEXT", 1) {
        return gitGoto(v, g, 1)
    }
    if abbrev(a, "PREV", 1) || abbrev(a, "PREVIOUS", 1) {
        return gitGoto(v, g, -1)
    }
    if abbrev(a, "DIFF", 1) {
        return gitShow(v, g)
    }
    if abbrev(a, "REVERT", 3) {
        return gitRevert(v, g)
    }
    return badOperand(v, s)
}

// gitStatus: IGIT STATUS.
func gitStatus(v *View) (string, bool) {
    g, _ := gitUpdate(v)
    if g.state != "OK" {
        w := g.why
        if w == "" {
            w = g.state
        }
        msgUTF8(v, "IGIT: "+w)
        return succeed()
    }
    add, chg, del := 0, 0, 0
    for _, h := range g.hunks {
        if h[3] == 0 {
            add += h[1]
        } else if h[1] == 0 {
            del += h[3]
        } else {
            chg += h[1]
            del += imax(0, h[3]-h[1])
        }
    }
    msgUTF8(v, "IGIT branch "+g.branch+" (against "+g.rev+"): "+itoa(len(g.hunks))+" change(s); "+
        itoa(add)+" added, "+itoa(chg)+" changed, "+itoa(del)+" deleted")
    return succeed()
}

// gitHunkAt is the hunk at line l.
func gitHunkAt(g *GitInfo, l int) ([4]int, bool) {
    for _, h := range g.hunks {
        if h[0] <= l && l < h[0]+imax(h[1], 1) {
            return h, true
        }
    }
    return [4]int{}, false
}

// gitGoto: IGIT NEXT and PREV.
func gitGoto(v *View, g *GitInfo, dir int) (string, bool) {
    l := -1
    if dir > 0 {
        for _, h := range g.hunks {
            if h[0] > v.cur {
                l = h[0]
                break
            }
        }
    } else {
        for _, h := range g.hunks {
            if h[0] < v.cur {
                l = h[0]
            }
        }
    }
    if l < 0 {
        return emsg(v, "No more changes")
    }
    v.cur = imin(l, eofl(v))
    return succeed()
}

// gitShow: IGIT DIFF.
func gitShow(v *View, g *GitInfo) (string, bool) {
    h, ok := gitHunkAt(g, v.cur)
    if !ok {
        return emsg(v, "No change at the current line")
    }
    msg(v, "@@ -"+itoa(h[2])+","+itoa(h[3])+" +"+itoa(h[0])+","+itoa(h[1])+" @@")
    for k := h[2]; k <= h[2]+h[3]-1; k++ {
        if k >= 1 && k <= len(g.base) {
            s := g.base[k-1]
            msg(v, "-"+tabExpand(v, decodeOr(v.codec, s)))
        }
    }
    for k := h[0]; k <= h[0]+h[1]-1; k++ {
        if k >= 1 && k <= v.nl() {
            msg(v, "+"+v.lt(k))
        }
    }
    return succeed()
}

// gitRevert: IGIT REVERT.
func gitRevert(v *View, g *GitInfo) (string, bool) {
    h, ok := gitHunkAt(g, v.cur)
    if !ok {
        return emsg(v, "No change at the current line")
    }
    var nw []string
    for k := h[2]; k <= h[2]+h[3]-1; k++ {
        if k >= 1 && k <= len(g.base) {
            nw = append(nw, decodeOr(v.codec, g.base[k-1]))
        }
    }
    deleteLines(v, h[0], h[1])
    insertLines(v, h[0]-1, nw, nil)
    v.fd.alt++
    v.cur = imin(h[0], eofl(v))
    msg(v, "Replaced "+itoa(h[1])+" line(s) with "+itoa(h[3])+" from "+g.rev)
    return succeed()
}
