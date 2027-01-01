// SET CURDIR: the editor's current directory.
//
// SET CURDIR dir makes dir the directory the editor is in: names typed
// after it (IEDIT, GET, PUT, SAVE ...), SHELL, the pick list and the
// macros (PROJECT, PGREP) are taken from it.  ~ is the home directory,
// - the directory before the last SET CURDIR.  The files being edited
// stay where they are; their names are shown relative to the new
// directory when below it, else in full.  The
// configuration read at the start (the project's .iedit) and the
// language servers running are as they were.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

import "os"

// CurdirPrev is the directory before the last SET CURDIR ("" if none).
var CurdirPrev string

// ChdirWhy is why directory d could not be made the current one.
func ChdirWhy(d string, err error) string {
    switch {
    case os.IsNotExist(err):
        return d + " does not exist"
    case os.IsPermission(err):
        return d + ": not allowed"
    }
    if fi, e := os.Stat(d); e == nil && !fi.IsDir() {
        return d + " is not a directory"
    }
    return d + ": " + err.Error()
}
