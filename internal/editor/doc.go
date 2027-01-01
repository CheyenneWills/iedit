// Package editor is the core of IEDIT: files and views, the primitives
// every change goes through and UNDO, targets, loading and saving,
// journals, watching files on disk, messages, and the command, SET and
// QUERY tables with their dispatch.  Packages above it put their commands
// in the tables and set the hooks (hooks.go) it calls them through.
package editor
