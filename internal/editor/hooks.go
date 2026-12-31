// Functions of packages above this one, set by them as they start.
package editor

// GitChanged is git.Changed.
var GitChanged func(v *View)

// ScrClose is screen.Close.
var ScrClose func()

// CmdLocate is commands.CmdLocate.
var CmdLocate func(v *View, s string) (string, bool)

// CmdShellTerminal is commands.CmdShellTerminal.
var CmdShellTerminal func(v *View, command string) (string, bool)

// MacroFile is macro.File.
var MacroFile func(name string) (string, bool)

// FileGrammar is syntax.FileGrammar.
var FileGrammar func(name, first string, hasFirst bool) any

// IndentCol is syntax.IndentCol.
var IndentCol func(v *View, l int) int

// IndentStep is syntax.IndentStep.
var IndentStep func(v *View, l int) int

// OutShutdown is screen.OutShutdown.
var OutShutdown func()

// LspRenamed is lsp.Renamed.
var LspRenamed func(fd *FData)

// RunMacro is macro.RunMacro.
var RunMacro func(v *View, path, name, args string) (string, bool)

// LspSaved is lsp.Saved.
var LspSaved func(v *View)

// SetSyntax is commands.SetSyntax.
var SetSyntax func(v *View, s string) (string, bool)

// RemoteShutdown is remote.Shutdown.
var RemoteShutdown func()
