// The tables of commands, SET options and QUERY items, put together
// above the packages, where every package's handlers can be named.

package tables

import (
    "iedit/internal/commands"
    _ "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/fuzzy"
    "iedit/internal/git"
    "iedit/internal/lsp"
    "iedit/internal/macro"
    _ "iedit/internal/remote"
    "iedit/internal/screen"
    "iedit/internal/spell"
    "iedit/internal/syntax"
    _ "iedit/internal/utils"
)

// Init sets the editor's global state as it starts: the command, SET and
// QUERY tables, default colors and settings, and the subsystems (macros,
// language servers, the speller, grammars).
func Init() {
    macro.ProfileStarted = false // (no profile has run: the next runs its [startup])
    macro.Init()
    lsp.Init()
    spell.Init()
    syntax.Init()

    screen.TermTitle.On, screen.TermTitle.Format, screen.TermTitle.Shown = true, "iedit - %n", ""
    editor.StayOpen = false
    commands.PrefixSyns = map[string]string{}
    editor.NondispChar = "\""
    commands.RingMisc = map[string]string{}

    // the initial COLOR settings (each view gets a copy)
    editor.BaseColors = map[string]*editor.Color{}
    for _, a := range []string{"ARROW", "CURLINE", "IDLINE", "PENDING", "SCALE", "STATAREA", "TABLINE"} {
        editor.BaseColors[a] = editor.NewColor("DEFAULT", "NONE", true)
    }
    for _, a := range []string{"CMDLINE", "FILEAREA", "PREFIX", "SHADOW", "TOFEOF"} {
        editor.BaseColors[a] = editor.NewColor("DEFAULT", "NONE", false)
    }
    editor.BaseColors["MSGLINE"] = editor.NewColor("RED", "NONE", true)
    // syntax coloring: the classes the shipped grammars use
    editor.Syncolors = map[string]*editor.Color{}
    editor.Syncolors["KEYWORD"] = editor.NewColor("WHITE", "NONE", true)
    editor.Syncolors["TYPE"] = editor.NewColor("GREEN", "NONE", true)
    editor.Syncolors["BUILTIN"] = editor.NewColor("TURQUOISE", "NONE", true)
    editor.Syncolors["COMMENT"] = editor.NewColor("TURQUOISE", "NONE", false)
    editor.Syncolors["STRING"] = editor.NewColor("YELLOW", "NONE", false)
    editor.Syncolors["NUMBER"] = editor.NewColor("PINK", "NONE", false)
    editor.Syncolors["PREPROC"] = editor.NewColor("PINK", "NONE", true)
    editor.Syncolors["LABEL"] = editor.NewColor("YELLOW", "NONE", true)
    editor.Syncolors["FUNCTION"] = editor.NewColor("BLUE", "NONE", true)
    editor.BaseColors["DIAGERROR"] = editor.NewColor("RED", "UNDERLINE", true)
    editor.BaseColors["DIAGWARNING"] = editor.NewColor("YELLOW", "UNDERLINE", true)
    editor.BaseColors["DIAGINFO"] = editor.NewColor("TURQUOISE", "UNDERLINE", false)
    editor.BaseColors["INACTIVE"] = editor.NewColor("244", "NONE", false)
    editor.BaseColors["OCCURRENCE"] = editor.NewColor("DEFAULT", "NONE", false, "238")
    editor.BaseColors["OCCWRITE"] = editor.NewColor("DEFAULT", "UNDERLINE", false, "238")
    editor.BaseColors["MATCH"] = editor.NewColor("DEFAULT", "REVVIDEO", false)
    editor.BaseColors["BLOCK"] = editor.NewColor("WHITE", "REVVIDEO", false)
    editor.BaseColors["CBLOCK"] = editor.NewColor("YELLOW", "REVVIDEO", false)
    editor.BaseColors["HIGHLIGHT"] = editor.NewColor("DEFAULT", "NONE", false, "BLUE")
    editor.BaseColors["OVERLAY"] = editor.NewColor("WHITE", "NONE", false, "BLUE")
    editor.BaseColors["TABMARK"] = editor.NewColor("245", "NONE", false)
    editor.BaseColors["GITADD"] = editor.NewColor("GREEN", "NONE", false)
    editor.BaseColors["GITCHANGE"] = editor.NewColor("YELLOW", "NONE", false)
    editor.BaseColors["GITDELETE"] = editor.NewColor("RED", "NONE", false)
    editor.BaseColors["GITBLAME"] = editor.NewColor("TURQUOISE", "NONE", false)
    editor.BaseColors["PICKMATCH"] = editor.NewColor("YELLOW", "NONE", true)
    editor.BaseColors["BRACKET"] = editor.NewColor("YELLOW", "NONE", true, "BLUE")
    editor.BaseColors["BRACKETERR"] = editor.NewColor("WHITE", "NONE", true, "RED")
    // (the band between the prefix area and the text: almost black)
    editor.BaseColors["GAP"] = editor.NewColor("DEFAULT", "NONE", false, "232")
    editor.BaseColors["GUTTER"] = editor.NewColor("TURQUOISE", "NONE", false, "232")
    editor.BaseColors["SPELL"] = editor.NewColor("PINK", "UNDERLINE", false)
    // (the help box's: on OVERLAY's background)
    editor.BaseColors["HELPTITLE"] = editor.NewColor("YELLOW", "NONE", true)
    editor.BaseColors["HELPENTRY"] = editor.NewColor("TURQUOISE", "NONE", true)
    editor.BaseColors["HELPEMPH"] = editor.NewColor("WHITE", "NONE", true)

    editor.TgtInit()
    setInit()
    queryInit()
    editor.Synonyms = nil
    editor.Commands = []editor.CmdEntry{
        {Name: "ADD", Min: 1, Fn: commands.CmdAdd},
        {Name: "ALTER", Min: 2, Fn: commands.CmdAlter},
        {Name: "CANCEL", Min: 6, Fn: commands.CmdCancel},
        {Name: "MERGE", Min: 2, Fn: commands.CmdMerge},
        {Name: "MODIFY", Min: 3, Fn: commands.CmdModify},
        {Name: "SORT", Min: 4, Fn: commands.CmdSort},
        {Name: "TYPE", Min: 1, Fn: commands.CmdType},
        {Name: "CAPPEND", Min: 2, Fn: commands.CmdCappend},
        {Name: "CDELETE", Min: 2, Fn: commands.CmdCdelete},
        {Name: "CFIRST", Min: 2, Fn: commands.CmdCfirst},
        {Name: "CINSERT", Min: 2, Fn: commands.CmdCinsert},
        {Name: "CLAST", Min: 3, Fn: commands.CmdClast},
        {Name: "CLOCATE", Min: 2, Fn: commands.CmdClocate},
        {Name: "COVERLAY", Min: 3, Fn: commands.CmdCoverlay},
        {Name: "CREPLACE", Min: 2, Fn: commands.CmdCreplace},
        {Name: "GET", Min: 3, Fn: commands.CmdGet},
        {Name: "OVERLAY", Min: 1, Fn: commands.CmdOverlay},
        {Name: "PUT", Min: 3, Fn: commands.CmdPut},
        {Name: "PUTD", Min: 4, Fn: commands.CmdPutd},
        {Name: "REPLACE", Min: 1, Fn: commands.CmdReplace},
        {Name: "LOWERCAS", Min: 3, Fn: commands.CmdLowercas},
        {Name: "REFRESH", Min: 7, Fn: commands.CmdRefresh},
        {Name: "RELOAD", Min: 6, Fn: commands.CmdReload},
        {Name: "REPEAT", Min: 4, Fn: commands.CmdRepeat},
        {Name: "SHIFT", Min: 2, Fn: commands.CmdShift},
        {Name: "SHELL", Min: 3, Fn: commands.CmdShell},
        {Name: "CMS", Min: 3, Fn: commands.CmdShell},
        {Name: "UPPERCAS", Min: 3, Fn: commands.CmdUppercas},
        {Name: "COMMAND", Min: 7, Fn: commands.CmdCommand},
        {Name: "MACRO", Min: 5, Fn: macro.CmdMacro},
        {Name: "PRESERVE", Min: 4, Fn: commands.CmdPreserve},
        {Name: "RESTORE", Min: 4, Fn: commands.CmdRestore},
        {Name: "COPY", Min: 2, Fn: commands.CmdCopy},
        {Name: "DUPLICAT", Min: 3, Fn: commands.CmdDuplicat},
        {Name: "FIND", Min: 1, Fn: commands.CmdFind},
        {Name: "FINDUP", Min: 5, Fn: commands.CmdFindup},
        {Name: "FUP", Min: 2, Fn: commands.CmdFindup},
        {Name: "JOIN", Min: 1, Fn: commands.CmdJoin},
        {Name: "MOVE", Min: 2, Fn: commands.CmdMove},
        {Name: "NFIND", Min: 2, Fn: commands.CmdNfind},
        {Name: "NFINDUP", Min: 6, Fn: commands.CmdNfindup},
        {Name: "NFUP", Min: 3, Fn: commands.CmdNfindup},
        {Name: "RESET", Min: 3, Fn: commands.CmdReset},
        {Name: "SCHANGE", Min: 7, Fn: commands.CmdSchangeCmd},
        {Name: "SOS", Min: 3, Fn: commands.CmdSos},
        {Name: "SPLIT", Min: 2, Fn: commands.CmdSplit},
        {Name: "SPLTJOIN", Min: 8, Fn: commands.CmdSpltjoin},
        {Name: "SPELL", Min: 5, Fn: spell.CmdSpell},
        {Name: "XEDIT", Min: 1, Fn: commands.CmdIedit}, // (IEDIT's other name)
        {Name: "IEDIT", Min: 2, Fn: commands.CmdIedit},
        {Name: "ALL", Min: 3, Fn: commands.CmdAll},
        {Name: "BACKWARD", Min: 2, Fn: commands.CmdBackward},
        {Name: "BOTTOM", Min: 1, Fn: commands.CmdBottom},
        {Name: "CHANGE", Min: 1, Fn: commands.CmdChange},
        {Name: "COUNT", Min: 3, Fn: commands.CmdCount},
        {Name: "EXTRACT", Min: 3, Fn: commands.CmdExtract},
        {Name: "QUERY", Min: 1, Fn: commands.CmdQuery},
        {Name: "STATUS", Min: 4, Fn: commands.CmdStatus},
        {Name: "CURSOR", Min: 3, Fn: commands.CmdCursor},
        {Name: "MSG", Min: 3, Fn: commands.CmdMsg},
        {Name: "EMSG", Min: 4, Fn: commands.CmdEmsg},
        {Name: "CMSG", Min: 4, Fn: commands.CmdCmsg},
        {Name: "CMATCH", Min: 3, Fn: commands.CmdCmatch},
        {Name: "DELETE", Min: 3, Fn: commands.CmdDelete},
        {Name: "DOWN", Min: 1, Fn: commands.CmdNext},
        {Name: "FFILE", Min: 2, Fn: commands.CmdFfile},
        {Name: "FILE", Min: 4, Fn: commands.CmdFile},
        {Name: "FOLD", Min: 4, Fn: commands.CmdFold},
        {Name: "FORWARD", Min: 2, Fn: commands.CmdForward},
        {Name: "INPUT", Min: 1, Fn: commands.CmdInput},
        {Name: "COMPRESS", Min: 4, Fn: commands.CmdCompress},
        {Name: "EXPAND", Min: 3, Fn: commands.CmdExpand},
        {Name: "POWERINP", Min: 3, Fn: commands.CmdPowerinp},
        {Name: "LEFT", Min: 2, Fn: commands.CmdLeft},
        {Name: "LOCATE", Min: 1, Fn: commands.CmdLocate},
        {Name: "NEXT", Min: 1, Fn: commands.CmdNext},
        {Name: "QQUIT", Min: 2, Fn: commands.CmdQquit},
        {Name: "QUIT", Min: 4, Fn: commands.CmdQuit},
        {Name: "RIGHT", Min: 2, Fn: commands.CmdRight},
        {Name: "RECOVER", Min: 3, Fn: commands.CmdRecover},
        {Name: "HEXTYPE", Min: 4, Fn: commands.CmdHextype},
        {Name: "SUPERSET", Min: 3, Fn: commands.CmdSuperset},
        {Name: "RGTLEFT", Min: 7, Fn: commands.CmdRgtleft},
        {Name: "SAVE", Min: 4, Fn: commands.CmdSaveCmd},
        {Name: "SSAVE", Min: 2, Fn: commands.CmdSsave},
        {Name: "SET", Min: 3, Fn: commands.SetCommand},
        {Name: "TOP", Min: 3, Fn: commands.CmdTop},
        {Name: "UNDO", Min: 4, Fn: commands.CmdUndo},
        {Name: "MARK", Min: 4, Fn: commands.CmdMark},
        {Name: "CLIPBOARD", Min: 4, Fn: commands.CmdClipboard},
        {Name: "FILLBOX", Min: 4, Fn: commands.CmdFillbox},
        {Name: "LSP", Min: 3, Fn: lsp.CmdLsp},
        {Name: "IGIT", Min: 4, Fn: git.CmdGit},
        {Name: "HELP", Min: 1, Fn: commands.CmdHelp},
        {Name: "FUZZY", Min: 3, Fn: fuzzy.CmdFuzzy},
        {Name: "SHOWKEY", Min: 5, Fn: commands.CmdShowkey},
        {Name: "JOURNAL", Min: 4, Fn: commands.CmdJournal},
        {Name: "OVERLAYBOX", Min: 8, Fn: commands.CmdOverlaybox},
        {Name: "TAG", Min: 3, Fn: commands.CmdTag},
        {Name: "REDO", Min: 4, Fn: commands.CmdRedo},
        {Name: "UP", Min: 1, Fn: commands.CmdUp},
    }
}

// queryInit makes the table of QUERY (and EXTRACT) items: each name, its
// shortest abbreviation and the function that answers it.
func queryInit() {
    commands.QueryItems = []commands.QueryEntry{
        {Name: "ALT", Min: 3, Fn: commands.QAlt}, {Name: "APL", Min: 3, Fn: commands.QMisc},
        {Name: "ARBCHAR", Min: 3, Fn: commands.QArbchar}, {Name: "AUTOSAVE", Min: 2, Fn: commands.QAutosave},
        {Name: "BACKUP", Min: 5, Fn: commands.QBackup}, {Name: "CASE", Min: 4, Fn: commands.QCase}, {Name: "CLIPBOARD", Min: 4, Fn: commands.QClipboard},
        {Name: "CMDLINE", Min: 3, Fn: commands.QCmdline}, {Name: "COLOR", Min: 5, Fn: commands.QColor},
        {Name: "COLOUR", Min: 6, Fn: commands.QColor}, {Name: "COLUMN", Min: 3, Fn: commands.QColumn},
        {Name: "CURLINE", Min: 4, Fn: commands.QCurline}, {Name: "CURSOR", Min: 4, Fn: commands.QCursor}, {Name: "CURDIR", Min: 4, Fn: commands.QCurdir},
        {Name: "DISPLAY", Min: 4, Fn: commands.QDisplay}, {Name: "EOF", Min: 3, Fn: commands.QEof},
        {Name: "ETMODE", Min: 6, Fn: commands.QMisc}, {Name: "FMODE", Min: 2, Fn: commands.QFmode},
        {Name: "FNAME", Min: 2, Fn: commands.QFname}, {Name: "FTYPE", Min: 2, Fn: commands.QFtype},
        {Name: "FULLREAD", Min: 4, Fn: commands.QMisc}, {Name: "HEX", Min: 3, Fn: commands.QHex},
        {Name: "IMAGE", Min: 2, Fn: commands.QMisc}, {Name: "IMPCMSCP", Min: 3, Fn: commands.QMisc},
        {Name: "FUZZY", Min: 3, Fn: fuzzy.QFuzzy},
        {Name: "AUTOINDENT", Min: 5, Fn: commands.QAutoindent}, {Name: "GUTTER", Min: 3, Fn: commands.QGutter},
        {Name: "LASTMSG", Min: 4, Fn: commands.QLastmsg}, {Name: "LENGTH", Min: 3, Fn: commands.QLength},
        {Name: "LINE", Min: 2, Fn: commands.QLine}, {Name: "LINEND", Min: 5, Fn: commands.QLinend},
        {Name: "REGEX", Min: 3, Fn: commands.QRegex}, {Name: "REXX", Min: 4, Fn: macro.QRexx},
        {Name: "BLOCK", Min: 5, Fn: commands.QBlock}, {Name: "HIGHLIGHT", Min: 4, Fn: commands.QHighlight},
        {Name: "MOUSE", Min: 5, Fn: commands.QMouse}, {Name: "MEMORY", Min: 3, Fn: commands.QMemory}, {Name: "LSP", Min: 3, Fn: lsp.QLsp}, {Name: "DIAGNOSTICS", Min: 4, Fn: lsp.QDiagnostics},
        {Name: "IGIT", Min: 4, Fn: git.QGit}, {Name: "JOURNAL", Min: 4, Fn: commands.QJournal},
        {Name: "SPELL", Min: 5, Fn: spell.QSpell}, {Name: "SPELLCLASS", Min: 6, Fn: spell.QSpellclass},
        {Name: "LSCREEN", Min: 2, Fn: commands.QLscreen}, {Name: "MACRO", Min: 5, Fn: commands.QMisc}, {Name: "MACROPATH", Min: 6, Fn: macro.QMacropath},
        {Name: "MSGLINE", Min: 4, Fn: commands.QMsgline}, {Name: "MSGMODE", Min: 4, Fn: commands.QMsgmode},
        {Name: "NBFILE", Min: 3, Fn: commands.QNbfile}, {Name: "NONDISP", Min: 4, Fn: commands.QNondisp},
        {Name: "NULLS", Min: 3, Fn: commands.QMisc}, {Name: "NUMBER", Min: 3, Fn: commands.QNumber},
        {Name: "PF", Min: 2, Fn: commands.QPf}, {Name: "F", Min: 1, Fn: commands.QF}, {Name: "PA", Min: 2, Fn: commands.QPa}, {Name: "POINT", Min: 1, Fn: commands.QPoint},
        {Name: "KEY", Min: 3, Fn: commands.QKey},
        {Name: "PREFIX", Min: 3, Fn: commands.QPrefix}, {Name: "RANGE", Min: 3, Fn: commands.QRange},
        {Name: "PENDING", Min: 4, Fn: commands.QPending},
        {Name: "RECFM", Min: 4, Fn: commands.QMisc}, {Name: "REMOTE", Min: 4, Fn: commands.QMisc},
        {Name: "RESERVED", Min: 5, Fn: commands.QReserved}, {Name: "RING", Min: 4, Fn: commands.QRing},
        {Name: "SCALE", Min: 4, Fn: commands.QScale}, {Name: "SCOPE", Min: 5, Fn: commands.QScope},
        {Name: "SCREEN", Min: 3, Fn: commands.QScreen}, {Name: "SELECT", Min: 3, Fn: commands.QSelect},
        {Name: "SERIAL", Min: 3, Fn: commands.QMisc}, {Name: "SHADOW", Min: 4, Fn: commands.QShadow}, {Name: "SHOWMATCH", Min: 5, Fn: commands.QShowmatch},
        {Name: "SHOWCLASS", Min: 6, Fn: commands.QShowclass},
        {Name: "FLSCREEN", Min: 2, Fn: commands.QFlscreen}, {Name: "INPMODE", Min: 3, Fn: commands.QInpmode}, {Name: "NBSCOPE", Min: 3, Fn: commands.QNbscope},
        {Name: "TERMINAL", Min: 4, Fn: commands.QTerminal},
        {Name: "SEMANTIC", Min: 3, Fn: lsp.QSemantic}, {Name: "OCCURRENCES", Min: 3, Fn: lsp.QOccurrences},
        {Name: "SIDCODE", Min: 3, Fn: commands.QMisc}, {Name: "SIZE", Min: 3, Fn: commands.QSize},
        {Name: "SPAN", Min: 4, Fn: commands.QSpan}, {Name: "SPILL", Min: 5, Fn: commands.QSpill},
        {Name: "LASTLORC", Min: 5, Fn: commands.QLastlorc},
        {Name: "STAY", Min: 4, Fn: commands.QStay}, {Name: "SYNONYM", Min: 3, Fn: commands.QSynonym},
        {Name: "SYNTAX", Min: 4, Fn: commands.QSyntax}, {Name: "SYNRULE", Min: 4, Fn: commands.QSynrule}, {Name: "SEARCH", Min: 4, Fn: commands.QSearch},
        {Name: "SYNCOLOR", Min: 4, Fn: commands.QSyncolor}, {Name: "SYNCOLOUR", Min: 9, Fn: commands.QSyncolor},
        {Name: "TABS", Min: 4, Fn: commands.QTabs}, {Name: "TABSIN", Min: 5, Fn: commands.QTabsin}, {Name: "INDENT", Min: 3, Fn: commands.QIndent}, {Name: "LINEJOIN", Min: 5, Fn: commands.QLinejoin},
        {Name: "CTLCHAR", Min: 3, Fn: commands.QCtlchar},
        {Name: "TABDISPLAY", Min: 4, Fn: commands.QTabdisplay},
        {Name: "TARGET", Min: 4, Fn: commands.QTarget}, {Name: "TEXT", Min: 4, Fn: commands.QMisc},
        {Name: "TEXTWRAP", Min: 5, Fn: commands.QTextwrap}, {Name: "TIMECHECK", Min: 5, Fn: commands.QTimecheck}, {Name: "READONLY", Min: 5, Fn: commands.QReadonly}, {Name: "TITLE", Min: 3, Fn: commands.QTitle}, {Name: "STAYOPEN", Min: 8, Fn: commands.QStayopen},
        {Name: "STREAM", Min: 3, Fn: commands.QStream}, {Name: "FILLER", Min: 3, Fn: commands.QFiller}, {Name: "BFSLINE", Min: 4, Fn: commands.QBfsline},
        {Name: "TRAILING", Min: 5, Fn: commands.QTrailing},
        {Name: "TOF", Min: 3, Fn: commands.QTof}, {Name: "TOFEOF", Min: 6, Fn: commands.QTofeof},
        {Name: "TRUNC", Min: 2, Fn: commands.QTrunc}, {Name: "VARBLANK", Min: 3, Fn: commands.QVarblank},
        {Name: "VERIFY", Min: 1, Fn: commands.QVerify}, {Name: "VERSHIFT", Min: 4, Fn: commands.QVershift},
        {Name: "WRAP", Min: 2, Fn: commands.QWrap},
        {Name: "ZONE", Min: 1, Fn: commands.QZone},
        {Name: "ACTION", Min: 3, Fn: commands.QAction}, {Name: "COLPTR", Min: 4, Fn: commands.QColptr},
        {Name: "ENTER", Min: 3, Fn: commands.QEnter}, {Name: "EOL", Min: 3, Fn: commands.QEol},
        {Name: "TABLINE", Min: 4, Fn: commands.QTabline}, {Name: "TOL", Min: 3, Fn: commands.QTol},
        {Name: "UNIQUEID", Min: 4, Fn: commands.QUniqueid}, {Name: "UNTIL", Min: 3, Fn: commands.QUntil},
        {Name: "UPDATE", Min: 3, Fn: commands.QOff}, {Name: "WIDTH", Min: 1, Fn: commands.QWidth},
        {Name: "MASK", Min: 4, Fn: commands.QMask}, {Name: "VERSION", Min: 5, Fn: commands.QVersion},
        {Name: "=", Min: 1, Fn: commands.QEqual},
    }
}

// setInit makes the table of SET options: each name, its shortest
// abbreviation and the function that sets it.
func setInit() {
    editor.SetOptions = []editor.CmdEntry{
        {Name: "APL", Min: 3, Fn: commands.SetNoeffectOnoff},
        {Name: "ARBCHAR", Min: 3, Fn: commands.SetArbchar},
        {Name: "COLOR", Min: 5, Fn: commands.SetColor},
        {Name: "COLOUR", Min: 6, Fn: commands.SetColor},
        {Name: "CMDLINE", Min: 3, Fn: commands.SetCmdline},
        {Name: "CLIPBOARD", Min: 4, Fn: commands.SetClipboard},
        {Name: "CURLINE", Min: 4, Fn: commands.SetCurline},
        {Name: "CURSOR", Min: 4, Fn: commands.SetCursor},
        {Name: "CURDIR", Min: 4, Fn: commands.SetCurdir},
        {Name: "ETMODE", Min: 6, Fn: commands.SetNoeffectOnoff},
        {Name: "FULLREAD", Min: 4, Fn: commands.SetNoeffectOnoff},
        {Name: "IMAGE", Min: 2, Fn: commands.SetNoeffectImage},
        {Name: "IMPCMSCP", Min: 3, Fn: commands.SetNoeffectOnoff},
        {Name: "LINEND", Min: 5, Fn: commands.SetLinend},
        {Name: "AUTOINDENT", Min: 5, Fn: commands.SetAutoindent},
        {Name: "ALT", Min: 3, Fn: commands.SetAlt},
        {Name: "AUTOSAVE", Min: 2, Fn: commands.SetAutosave},
        {Name: "COLPTR", Min: 4, Fn: commands.SetColptr},
        {Name: "ENTER", Min: 3, Fn: commands.SetEnter},
        {Name: "HEX", Min: 3, Fn: commands.SetHex},
        {Name: "TABLINE", Min: 4, Fn: commands.SetTabline},
        {Name: "TOFEOF", Min: 6, Fn: commands.SetTofeof},
        {Name: "MASK", Min: 4, Fn: commands.SetMask},
        {Name: "GUTTER", Min: 3, Fn: commands.SetGutter},
        {Name: "FUZZY", Min: 3, Fn: fuzzy.SetFuzzy},
        {Name: "REGEX", Min: 3, Fn: commands.SetRegex},
        {Name: "REXX", Min: 4, Fn: macro.SetRexx},
        {Name: "MACRO", Min: 5, Fn: commands.SetNoeffectOnoff}, {Name: "MACROPATH", Min: 6, Fn: macro.SetMacropath},
        {Name: "MSGLINE", Min: 4, Fn: commands.SetMsgline},
        {Name: "MSGMODE", Min: 4, Fn: commands.SetMsgmode},
        {Name: "NONDISP", Min: 4, Fn: commands.SetNondisp},
        {Name: "NULLS", Min: 3, Fn: commands.SetNoeffectOnoff},
        {Name: "RECFM", Min: 4, Fn: commands.SetNoeffect},
        {Name: "REMOTE", Min: 4, Fn: commands.SetNoeffectOnoff},
        {Name: "RANGE", Min: 3, Fn: commands.SetRange},
        {Name: "RESERVED", Min: 5, Fn: commands.SetReserved},
        {Name: "SERIAL", Min: 3, Fn: commands.SetNoeffect},
        {Name: "SIDCODE", Min: 3, Fn: commands.SetNoeffect},
        {Name: "SPILL", Min: 5, Fn: commands.SetSpill},
        {Name: "LASTLORC", Min: 5, Fn: commands.SetLastlorc},
        {Name: "HIGHLIGHT", Min: 4, Fn: commands.SetHighlight},
        {Name: "MOUSE", Min: 5, Fn: commands.SetMouse},
        {Name: "SYNONYM", Min: 3, Fn: commands.SetSynonym},
        {Name: "SYNTAX", Min: 4, Fn: commands.SetSyntax},
        {Name: "SYNCOLOR", Min: 4, Fn: commands.SetSyncolor},
        {Name: "SYNCOLOUR", Min: 9, Fn: commands.SetSyncolor},
        {Name: "TABS", Min: 4, Fn: commands.SetTabs},
        {Name: "TABSIN", Min: 5, Fn: commands.SetTabsin}, {Name: "INDENT", Min: 3, Fn: commands.SetIndent}, {Name: "LINEJOIN", Min: 5, Fn: commands.SetLinejoin},
        {Name: "CTLCHAR", Min: 3, Fn: commands.SetCtlchar},
        {Name: "TABDISPLAY", Min: 4, Fn: commands.SetTabdisplay},
        {Name: "TEXT", Min: 4, Fn: commands.SetNoeffectOnoff},
        {Name: "TIMECHECK", Min: 5, Fn: commands.SetTimecheck},
        {Name: "READONLY", Min: 5, Fn: commands.SetReadonly},
        {Name: "FNAME", Min: 2, Fn: commands.SetFname}, {Name: "FTYPE", Min: 2, Fn: commands.SetFtype}, {Name: "FMODE", Min: 2, Fn: commands.SetFmode},
        {Name: "STREAM", Min: 3, Fn: commands.SetStream}, {Name: "FILLER", Min: 3, Fn: commands.SetFiller}, {Name: "BFSLINE", Min: 4, Fn: commands.SetBfsline},
        {Name: "TITLE", Min: 3, Fn: commands.SetTitle}, {Name: "STAYOPEN", Min: 8, Fn: commands.SetStayopen},
        {Name: "TRAILING", Min: 5, Fn: commands.SetTrailing},
        {Name: "TRUNC", Min: 2, Fn: commands.SetTrunc},
        {Name: "BACKUP", Min: 5, Fn: commands.SetBackup},
        {Name: "CASE", Min: 4, Fn: commands.SetCase},
        {Name: "DISPLAY", Min: 4, Fn: commands.SetDisplay},
        {Name: "KEY", Min: 3, Fn: commands.SetKey},
        {Name: "KEYDEF", Min: 4, Fn: commands.SetKeydef},
        {Name: "LSP", Min: 3, Fn: lsp.SetLsp},
        {Name: "SEMANTIC", Min: 3, Fn: lsp.SetSemantic},
        {Name: "OCCURRENCES", Min: 3, Fn: lsp.SetOccurrences},
        {Name: "IGIT", Min: 4, Fn: git.SetGit},
        {Name: "SPELL", Min: 5, Fn: spell.SetSpell}, {Name: "SPELLCLASS", Min: 6, Fn: spell.SetSpellclass},
        {Name: "JOURNAL", Min: 4, Fn: commands.SetJournal},
        {Name: "NUMBER", Min: 3, Fn: commands.SetNumber},
        {Name: "PF", Min: 2, Fn: commands.SetPf},
        {Name: "PA", Min: 2, Fn: commands.SetPa},
        {Name: "POINT", Min: 1, Fn: commands.SetPoint},
        {Name: "PENDING", Min: 4, Fn: commands.SetPending},
        {Name: "PREFIX", Min: 3, Fn: commands.SetPrefix},
        {Name: "SCALE", Min: 4, Fn: commands.SetScale},
        {Name: "SCREEN", Min: 3, Fn: commands.SetScreen},
        {Name: "SCOPE", Min: 5, Fn: commands.SetScope},
        {Name: "SELECT", Min: 3, Fn: commands.SetSelect},
        {Name: "SHADOW", Min: 4, Fn: commands.SetShadow},
        {Name: "SHOWMATCH", Min: 5, Fn: commands.SetShowmatch},
        {Name: "SHOWCLASS", Min: 6, Fn: commands.SetShowclass},
        {Name: "SPAN", Min: 4, Fn: commands.SetSpan},
        {Name: "STAY", Min: 4, Fn: commands.SetStay},
        {Name: "TEXTWRAP", Min: 5, Fn: commands.SetTextwrap},
        {Name: "VARBLANK", Min: 3, Fn: commands.SetVarblank},
        {Name: "VERIFY", Min: 1, Fn: commands.SetVerify},
        {Name: "WRAP", Min: 2, Fn: commands.SetWrap},
        {Name: "ZONE", Min: 1, Fn: commands.SetZone},
    }
}
