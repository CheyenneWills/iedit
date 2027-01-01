// Functions of packages above this one, set by them as they start.
package commands

import "iedit/internal/editor"

// RemoteClosed is remote.Closed.
var RemoteClosed func(fd *editor.FData)

// FuzzyFiles is fuzzy.Files.
var FuzzyFiles func(v *editor.View, s, opts, root string) (string, bool)

// ProfileName is macro.ProfileName.
var ProfileName func(opt string) string

// RunProfileArgs is macro.RunProfileArgs.
var RunProfileArgs func(v *editor.View, name, args string) (string, bool)
