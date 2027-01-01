// Functions of packages above this one, set by them as they start.
package screen

import "iedit/internal/editor"

// GitBlameLine is git.BlameLine.
var GitBlameLine func(v *editor.View, ln int) (string, bool)

// GitBlameOn is git.BlameOn.
var GitBlameOn func(v *editor.View) bool

// GitBlameText is git.BlameText.
var GitBlameText func(v *editor.View) (string, bool)

// BlockRuns is commands.BlockRuns.
var BlockRuns func(v *editor.View, l, col, ln int) []editor.Run

// GitBranchShown is git.BranchShown.
var GitBranchShown func(v *editor.View) string

// RemoteDir is remote.Dir.
var RemoteDir func() (string, bool)

// RemoteDone is remote.Done.
var RemoteDone func(req *editor.RemoteReq)

// IeditOpenSpec is commands.IeditOpenSpec.
var IeditOpenSpec func(v *editor.View, pos editor.FileSpec, orig, prof string, rest []string, np, ns, mem, pick bool) (string, bool)

// LspLineMsgs is lsp.LineMsgs.
var LspLineMsgs func(v *editor.View)

// LspMark is lsp.Mark.
var LspMark func(v *editor.View, l int) (string, string, bool)

// GitMarker is git.Marker.
var GitMarker func(v *editor.View, l int) (string, string, bool)

// LspOccRuns is lsp.OccRuns.
var LspOccRuns func(v *editor.View, l, col, ln int) []editor.Run

// RemoteProject is remote.Project.
var RemoteProject func(dir string) string

// SpellRuns is spell.Runs.
var SpellRuns func(v *editor.View, l, col, ln int) []editor.Run

// LspRuns is lsp.Runs.
var LspRuns func(v *editor.View, l, col, ln int) []editor.Run

// LspService is lsp.Service.
var LspService func()
