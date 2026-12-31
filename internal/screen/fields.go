// The screen's fields: building the map of what is where, and finding
// the field at a place.

package screen

import (
    "sort"
    "strings"

    "iedit/internal/editor"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// scrMapBuild maps each place on the screen to the field there (not one
// that covers others: the cursor and typing go to what is under it).
func scrMapBuild() {
    editor.Scr.FieldAt = make([][]int, editor.Scr.Rows)
    for r := range editor.Scr.FieldAt {
        editor.Scr.FieldAt[r] = make([]int, editor.Scr.Cols)
    }
    for i, f := range editor.Scr.Fields {
        if f.Cover || f.Row < 1 || f.Row > editor.Scr.Rows {
            continue
        }
        for c := f.Col; c <= f.Col+f.Len-1; c++ {
            if c >= 1 && c <= editor.Scr.Cols {
                editor.Scr.FieldAt[f.Row-1][c-1] = i + 1
            }
        }
    }
}

// scrUncover takes away the fields that cover others (at a key): what is
// under them shows again.
func scrUncover() {
    var keep []*editor.Field
    for _, f := range editor.Scr.Fields {
        if !f.Cover {
            keep = append(keep, f)
        }
    }
    if len(keep) == len(editor.Scr.Fields) {
        return
    }
    editor.Scr.Fields = keep
    scrMapBuild()
}

// Set replaces the screen contents with the fields fl, and puts the
// cursor at row, col.
func Set(fl []*editor.Field, row, col int) {
    editor.Scr.Undo = nil
    syntax.LiveReset() // (new fields: none colored live yet)
    fs := append([]*editor.Field(nil), fl...)
    // (in the order they are painted: a field that covers others last)
    sort.SliceStable(fs, func(i, j int) bool {
        if fs[i].Cover != fs[j].Cover {
            return fs[j].Cover
        }
        return (fs[i].Row-1)*editor.Scr.Cols+fs[i].Col < (fs[j].Row-1)*editor.Scr.Cols+fs[j].Col
    })
    editor.Scr.Fields = fs
    for _, f := range editor.Scr.Fields {
        if f.Scroll {
            // (the command line as it is: blanks at its end are the
            // command's)
            f.Val = f.Text
            f.Len = clipLen(f)
            scrScrollShow(f)
        }
    }
    for _, f := range editor.Scr.Fields {
        f.Len = clipLen(f)
        f.Text = utils.Left(f.Text, f.Len)
        f.Orig = f.Text
        f.Mdt = false
    }
    scrMapBuild()
    if row >= 1 && row <= editor.Scr.Rows {
        editor.Scr.Crow = row
    } else {
        editor.Scr.Crow = 1
    }
    if col >= 1 && col <= editor.Scr.Cols {
        editor.Scr.Ccol = col
    } else {
        editor.Scr.Ccol = 1
    }
    scrToInput()
}

// clipLen is f's length clipped at the right edge (0 if it does not fit
// at all).
func clipLen(f *editor.Field) int {
    n := f.Len
    if editor.Scr.Cols-f.Col+1 < n {
        n = editor.Scr.Cols - f.Col + 1
    }
    if n < 0 {
        n = 0
    }
    return n
}

// mapAt is scr.fieldAt[r][c] (1-based), 0 off the screen.
func mapAt(r, c int) int {
    // (the map may be the last size's, until the screen is drawn again)
    if r < 1 || r > editor.Scr.Rows || c < 1 || c > editor.Scr.Cols || r > len(editor.Scr.FieldAt) || c > len(editor.Scr.FieldAt[r-1]) {
        return 0
    }
    return editor.Scr.FieldAt[r-1][c-1]
}

// scrInputAt: is row r, column c in an unprotected field (or one the
// cursor may rest on) -- of area and logical screen s, if they are given?
func scrInputAt(r, c int, area string, s int) bool {
    if !(1 <= r && r <= editor.Scr.Rows && 1 <= c && c <= editor.Scr.Cols) {
        return false
    }
    i := mapAt(r, c)
    if i == 0 {
        return false
    }
    f := editor.Scr.Fields[i-1]
    if f.Prot && f.Rest == 0 {
        return false
    }
    if area != "" {
        a, _ := scrArea(f)
        if a != area || (s != 0 && f.Scr != s) {
            return false
        }
    }
    return true
}

// scrTypableAt: as scrInputAt, but only where something can be typed
// (not Top or End of File).
func scrTypableAt(r, c int, area string, s int) bool {
    if !scrInputAt(r, c, area, s) {
        return false
    }
    return editor.Scr.Fields[mapAt(r, c)-1].Rest == 0
}

// scrCursorArea is the area the cursor is in and its screen.
func scrCursorArea() *editor.AreaAt {
    i := Curfield()
    if i == 0 {
        return nil
    }
    f := editor.Scr.Fields[i-1]
    a, ok := scrArea(f)
    if !ok {
        return nil
    }
    return &editor.AreaAt{Area: a, Scr: f.Scr}
}

// scrToInput keeps the cursor on input (where it is, if it may rest
// there; else on the nearest field that takes typing).
func scrToInput() {
    if scrInputAt(editor.Scr.Crow, editor.Scr.Ccol, "", 0) && !(editor.Scr.PlaceTypable && !scrTypableAt(editor.Scr.Crow, editor.Scr.Ccol, "", 0)) {
        return
    }
    if editor.Scr.LastArea != nil && editor.Scr.LastArea.Area == "TEXT" {
        s := editor.Scr.LastArea.Scr
        for d := 1; d <= editor.Scr.Rows; d++ {
            if scrTypableAt(editor.Scr.Crow-d, editor.Scr.Ccol, "TEXT", s) {
                editor.Scr.Crow -= d
                return
            }
            if scrTypableAt(editor.Scr.Crow+d, editor.Scr.Ccol, "TEXT", s) {
                editor.Scr.Crow += d
                return
            }
        }
    }
    for d := 1; d <= editor.Scr.Rows; d++ {
        if scrTypableAt(editor.Scr.Crow-d, editor.Scr.Ccol, "", 0) {
            editor.Scr.Crow -= d
            return
        }
        if scrTypableAt(editor.Scr.Crow+d, editor.Scr.Ccol, "", 0) {
            editor.Scr.Crow += d
            return
        }
    }
    scrHome()
}

// codecID is a name for codec c that tells it from every other, and
// changes as it does: for the screen's record of what a row shows.
func codecID(c *editor.Codec) string {
    if c == nil {
        return "&null"
    }
    // (a number of its own, not its address: a new codec where a freed
    // one was is another; FF a character or not shows differently)
    ff := "0"
    if c.Ff {
        ff = "1"
    }
    return strings.Join([]string{c.Kind, utils.Itoa(c.Nextb), utils.Itoa(c.Id), ff}, ":")
}
