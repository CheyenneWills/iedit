// SORT, ALTER, MODIFY, MERGE, CANCEL, TYPE, HEXTYPE and SUPERSET.

package commands

import (
    "sort"
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// CmdSort: SORT target [A|D] [col1 col2 ...].
func CmdSort(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    t, ok := editor.TgtScan(sc)
    if !ok {
        if utils.Trim(s) == "" {
            return editor.Emsg(v, "Missing operand(s)")
        }
        return editor.Emsg(v, editor.TgtError)
    }
    desc, cols, why := sortOperands(editor.WordList(sc.TabEnd()))
    if why != "" {
        return editor.Emsg(v, why)
    }
    if len(v.Pending) > 0 {
        return editor.Emsg(v, "Prefix subcommand waiting...")
    }
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    // (STAY OFF: the last line sorted becomes current)
    if !v.Stay {
        defer func() { v.Cur = rg.Stayline }()
    }
    if rg.Last-rg.First < 1 {
        return editor.Succeed()
    }
    keys := sortKeys(v, rg, cols)
    order := sortOrder(keys, desc)
    // (refused as a change is: the levels and tags below are not text,
    // and would be sorted for lines that are not)
    if v.Fd.Readonly {
        editor.RoRefused = true
        return editor.Failed()
    }
    // (each line's selection level and tag go with it, logged for UNDO)
    var newl []string
    var news []int
    var newt []bool
    for _, o := range order {
        newl = append(newl, v.Lt(o.l))
        news = append(news, v.Ln(o.l).Sel)
        newt = append(newt, v.Ln(o.l).Tag)
    }
    n := 0
    for i, k := range keys {
        if editor.ReplaceLine(v, k.l, newl[i]) {
            n++
        }
        editor.SetLineAttrs(v, k.l, news[i], newt[i])
    }
    if n > 0 {
        v.Fd.Alt++
    }
    editor.Msg(v, utils.Itoa(len(keys))+" line(s) sorted")
    return editor.Succeed()
}

// sortOperands is SORT's operands after its target: descending (D) or
// not (A, the default), and the column pairs; why not, if they are
// wrong.
func sortOperands(w []string) (bool, []int, string) {
    desc := false
    if len(w) > 0 {
        if u := utils.Upper(w[0]); u == "A" || u == "D" {
            desc = u == "D"
            w = w[1:]
        }
    }
    if len(w)%2 == 1 {
        return false, nil, "Columns must be given in pairs"
    }
    var cols []int
    for ; len(w) > 0; w = w[2:] {
        a, ok1 := editor.Number(w[0])
        b, ok2 := editor.Number(w[1])
        if !ok1 || a <= 0 || !ok2 || b < a {
            return false, nil, "Invalid operand"
        }
        cols = append(cols, a, b)
    }
    if len(cols) == 0 {
        return false, nil, "No sort list given"
    }
    return desc, cols, ""
}

// sortLine is a line SORT sorts: its key, and its line number.
type sortLine struct {
    key string
    l   int
}

// sortKeys is the lines of rg with their keys from column pairs cols:
// a tab as the blanks it shows as, not its filler bytes; upper case with
// CASE IGNORE; columns past the longest line as its end (a key is not
// padded out to them).
func sortKeys(v *editor.View, rg *editor.TRange, cols []int) []sortLine {
    longest := 0
    for l := rg.First; l <= rg.Last; l++ {
        longest = utils.Imax(longest, len(v.Lt(l)))
    }
    for i := 1; i < len(cols); i += 2 {
        cols[i] = utils.Imin(cols[i], utils.Imax(cols[i-1], longest))
    }
    var keys []sortLine
    for l := rg.First; l <= rg.Last; l++ {
        t := editor.UntabAll(v, v.Lt(l))
        if v.CaseIgnore {
            t = utils.Upper(t)
        }
        keys = append(keys, sortLine{sortKey(t, cols), l})
    }
    return keys
}

// sortOrder is keys sorted, ascending or descending (desc); lines with
// the same key keep their order either way.
func sortOrder(keys []sortLine, desc bool) []sortLine {
    order := append([]sortLine(nil), keys...)
    sort.SliceStable(order, func(i, j int) bool {
        if order[i].key != order[j].key {
            return order[i].key < order[j].key
        }
        return order[i].l < order[j].l
    })
    if !desc {
        return order
    }
    // (runs of the same key, last run first, each in its own order)
    var out []sortLine
    for i := len(order) - 1; i >= 0; {
        j := i
        for j > 0 && order[j-1].key == order[i].key {
            j--
        }
        out = append(out, order[j:i+1]...)
        i = j - 1
    }
    return out
}

// sortKey is the sort key of line.
func sortKey(line string, cols []int) string {
    k := ""
    for i := 0; i < len(cols); i += 2 {
        a, b := cols[i], cols[i+1]
        if b > len(line)+1000000 {
            k += utils.From(line, a)
        } else {
            x, ok := utils.SubOK(line, a, utils.Imin(b, len(line))+1)
            if !ok {
                x = ""
            }
            k += utils.Left(x, b-a+1)
        }
    }
    return k
}

// CmdAlter: ALter char1 char2 [target [n|* [m]]].
func CmdAlter(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    w := sc.UptoOrEnd(utils.CsBlank)
    sc.Blanks()
    c1, ok := alterChar(v, w)
    if !ok {
        return editor.Failed()
    }
    w = sc.UptoOrEnd(utils.CsBlank)
    sc.Blanks()
    c2, ok := alterChar(v, w)
    if !ok {
        return editor.Failed()
    }
    rest := sc.TabEnd()
    // (the first, in byte order, of the delimiters not in them)
    d := ""
    if ds := utils.Cs("/!|;:,'\"#%&").Minus(utils.Cs(c1 + c2)).Str(); ds != "" {
        d = ds[:1]
    }
    // (the characters exactly; the target as CASE, ARBCHAR ... say)
    editor.ChangeExact = true
    defer func() { editor.ChangeExact = false }()
    return CmdChange(v, d+c1+d+c2+d+" "+rest)
}

// alterChar is ALTER's character w: itself, or two hexadecimal digits for
// the character with that code in v's character set.
func alterChar(v *editor.View, w string) (string, bool) {
    if len(w) == 1 {
        return w, true
    }
    if len(w) == 2 && utils.AllIn(utils.CsHex, w) {
        // (the character with that code, in the file's character set)
        n, _ := editor.Number("16r" + w)
        c, ok := editor.HexChar(v, n)
        if !ok {
            editor.Emsg(v, "Too many different characters for this file")
            return "", false
        }
        return c, true
    }
    editor.Emsg(v, "Invalid character: "+w)
    return "", false
}

// CmdModify: MODify option.
func CmdModify(v *editor.View, s string) (string, bool) {
    if utils.Trim(s) == "" {
        return editor.MissingOperand(v)
    }
    w := editor.WordList(s)
    if editor.SetLookup(w[0]) == nil {
        return editor.Emsg(v, "Invalid SET option: "+w[0])
    }
    r, ok := QueryGet(v, s)
    if !ok {
        return editor.Failed()
    }
    if r.Multi {
        return editor.Emsg(v, "MODIFY of "+r.Title+" is not supported")
    }
    v.Cmdtext = "SET " + editor.FromUTF8Or(v, queryLines(r)) // (the command line's characters)
    return editor.Succeed()
}

// CmdMerge: MErge target1 target2 [col].
func CmdMerge(v *editor.View, s string) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    sc := utils.Scan(s)
    t1, t2, ok := editor.TgtTwo(v, sc)
    if !ok {
        return editor.Failed()
    }
    col := 1
    if !sc.AtEnd() {
        k, ok := editor.Number(sc.Rest())
        if !ok || k <= 0 {
            return editor.BadOperand(v, sc.TabEnd())
        }
        if editor.TooFar(v, k) {
            return editor.Failed()
        }
        col = k
    }
    rg, ok := editor.RangeOf(v, t1)
    if !ok {
        return editor.Failed()
    }
    if rg.First > rg.Last {
        return editor.Emsg(v, "No line(s) to merge")
    }
    dr := editor.FindTarget(v, t2)
    if dr.Rc == 2 {
        return editor.Emsg(v, "Target not found")
    }
    d := dr.Line
    if d <= editor.Tofl(v) {
        return editor.Emsg(v, "Invalid destination")
    }
    // (the lines in the scope only, and onto those in it from d on: with
    // SCOPE DISPLAY, those shown)
    srcL := editor.ScopeLines(v, rg)
    if len(srcL) == 0 {
        return editor.Emsg(v, "No line(s) to merge")
    }
    n := len(srcL)
    isSrc := map[int]bool{}
    for _, l := range srcL {
        isSrc[l] = true
    }
    var dst []int // (0: a line to add at the end)
    for k := d; len(dst) < n; k++ {
        for k <= editor.Lastl(v) && !editor.InScope(v, k) {
            k++
        }
        if k > editor.Lastl(v) {
            dst = append(dst, 0)
            continue
        }
        if isSrc[k] {
            return editor.Emsg(v, "The lines to merge overlap the destination")
        }
        dst = append(dst, k)
    }
    var src []string
    for _, l := range srcL {
        src = append(src, v.Lt(l))
    }
    for i, k := range dst {
        if k == 0 {
            editor.InsertLines(v, editor.Lastl(v), []string{""}, nil)
            k = editor.Lastl(v)
            dst[i] = k
        }
        editor.ReplaceLine(v, k, overlayText(v, v.Lt(k), src[i], col, true))
    }
    // (kept for RECOVER in the file's order; deleted from the last: each
    // deleted moves those after it)
    var gone []string
    for _, x := range src {
        gone = append(gone, editor.ToUTF8(v, x))
    }
    editor.KeepForRecover(gone)
    above := 0
    for i := n - 1; i >= 0; i-- {
        editor.DeleteLines(v, srcL[i], 1)
        if srcL[i] < dst[n-1] {
            above++
        }
    }
    v.Cur = dst[n-1] - above
    v.Fd.Alt++
    editor.Msg(v, utils.Itoa(2*n)+" lines merged")
    return editor.Succeed()
}

func CmdCancel(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, s)
    }
    return "CANCEL", true
}

// CmdType: Type [target|*] [col1 [col2]].
func CmdType(v *editor.View, s string) (string, bool) {
    // (the target scanned as a target: /a b/ is one)
    sc := utils.Scan(s)
    sc.Blanks()
    t := editor.RelTarget(1)
    if !sc.AtEnd() {
        x, ok := editor.TgtScan(sc)
        if !ok {
            return editor.Emsg(v, editor.TgtError)
        }
        t = x
    }
    w := editor.WordList(sc.TabEnd())
    if len(w) > 2 {
        return editor.BadOperand(v, strings.Join(w[2:], " "))
    }
    c1, c2, hasC2 := 1, 0, false
    if len(w) > 0 {
        k, ok := editor.Number(w[0])
        if !ok || k < 1 {
            return editor.BadOperand(v, w[0])
        }
        c1 = k
    }
    if len(w) > 1 {
        k, ok := editor.Number(w[1])
        if !ok || k < c1 {
            return editor.BadOperand(v, w[1])
        }
        c2, hasC2 = k, true
    }
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    ls := editor.ScopeLines(v, rg)
    // (STAY OFF: the last line shown becomes the current line)
    if !v.Stay && len(ls) > 0 {
        defer func() { v.Cur = ls[len(ls)-1] }()
    }
    for _, l := range ls {
        // (columns past the line's end are as its end)
        line := v.Lt(l)
        e := len(line) + 1
        if hasC2 {
            e = utils.Imin(c2+1, e)
        }
        x := ""
        if c1 <= len(line) {
            x = utils.Sub(line, c1, e)
        }
        editor.Msg(v, x)
    }
    return editor.Succeed()
}

// CmdHextype: HEXType [target|*].
func CmdHextype(v *editor.View, s string) (string, bool) {
    t, ok := editor.OptTarget(v, utils.TrimBoth(s))
    if !ok {
        return editor.Failed()
    }
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    last := -1
    for _, l := range editor.ScopeLines(v, rg) {
        line := v.Lt(l)
        e := len(line) + 1
        if v.VerifyR != 0 {
            e = utils.Imin(v.VerifyR+1, e)
        }
        c1 := utils.Imax(1, v.VerifyL)
        x := ""
        if c1 <= len(line) {
            x, _ = utils.SubOK(line, c1, e)
        }
        b := editor.RawText(v, x)
        hex, chr := "", ""
        for i := 1; i <= len(b); i++ {
            c := b[i-1]
            hex += editor.HexByte(c)
            if c >= 33 && c < 128 {
                chr += string([]byte{c})
            } else if c == ' ' {
                chr += " "
            } else {
                chr += "."
            }
            chr += " "
            if i%4 == 0 {
                hex += " "
                chr += " "
            }
        }
        editor.Msg(v, utils.Trim(hex))
        editor.Msg(v, utils.Trim(chr))
        last = l
    }
    // (the last line shown is the current line, SET STAY ON or not --
    // XEDIT's behavior, checked on a real one)
    if last >= 0 {
        v.Cur = last
    }
    return editor.Succeed()
}

// CmdSuperset: SUPerset /option .../option .../.
func CmdSuperset(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    d, ok := sc.Move(1)
    if !ok {
        return editor.MissingOperand(v)
    }
    for !sc.AtEnd() {
        opt := sc.UptoOrEnd(utils.Cs(d))
        sc.Move(1)
        if utils.TrimBoth(opt) != "" {
            if _, ok := SetCommand(v, opt); !ok {
                return editor.Failed()
            }
        }
    }
    return editor.Succeed()
}
