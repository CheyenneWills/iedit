// The profile.
//
// A profile whose first line starts with #! is a macro.  Otherwise it is
// a plain file of commands, one per line.  Blank lines, and lines
// starting with #, * or /*, are ignored.  A line may also be written the
// way a Rexx profile writes commands -- 'SET CASE M I'; -- and the quotes
// and semicolon are removed.
//
// The profile is the file named by -p (or by the PROFILE option of the
// IEDIT command), else $IEDIT_PROFILE, else the first profile.iedit (or
// profile.xedit) in the configuration search path, else the macro
// PROFILE; -noprof skips it.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package utils

import "strings"

// RelOutside: is relative path r (filepath.Rel's) outside the directory
// it is from -- .. or ../...?  (A name ..foo is inside.)
func RelOutside(r string) bool { return r == ".." || strings.HasPrefix(r, "../") }
