// SYNONYM, MACRO, PRESERVE and RESTORE.

package commands

import (
    "iedit/internal/editor"
    "iedit/internal/utils"
)

func PutSynonym(s *editor.Synonym) {
    for i, x := range editor.Synonyms {
        if x.Name == s.Name {
            editor.Synonyms[i] = s
            return
        }
    }
    editor.Synonyms = append(editor.Synonyms, s)
}

func RemoveSynonym(name string) {
    for i, x := range editor.Synonyms {
        if x.Name == name {
            editor.Synonyms = append(editor.Synonyms[:i:i], editor.Synonyms[i+1:]...)
            return
        }
    }
}

// preserveCopy copies the settings PRESERVE saves from src to dst:
// LEFT/RIGHT and the SET options that are a view's (not CTLCHAR,
// MSGLINE or NONDISP).
func preserveCopy(dst, src *editor.View) {
    dst.ZoneL, dst.ZoneR = src.ZoneL, src.ZoneR
    dst.CaseUpper, dst.CaseIgnore = src.CaseUpper, src.CaseIgnore
    dst.ArbOn, dst.ArbChar = src.ArbOn, src.ArbChar
    dst.Wrap, dst.Stay, dst.Varblank = src.Wrap, src.Stay, src.Varblank
    dst.SpanOn, dst.SpanBlank, dst.SpanN = src.SpanOn, src.SpanBlank, src.SpanN
    dst.VerifyL, dst.VerifyR, dst.VerifyOn = src.VerifyL, src.VerifyR, src.VerifyOn
    dst.VerifyAreas = append([]editor.VArea(nil), src.VerifyAreas...)
    if src.VerifyAreas == nil {
        dst.VerifyAreas = nil
    }
    dst.Hshift, dst.Number, dst.Prefix, dst.Curline = src.Hshift, src.Number, src.Prefix, src.Curline
    dst.Scale, dst.ScalePos = src.Scale, src.ScalePos
    dst.Msgmode = src.Msgmode
    dst.Tabs = append([]int(nil), src.Tabs...)
    dst.Trunc, dst.Spill, dst.Linend, dst.Rxchar = src.Trunc, src.Spill, src.Linend, src.Rxchar
    if src.Highlight != nil {
        h := *src.Highlight
        dst.Highlight = &h
    } else {
        dst.Highlight = nil
    }
    dst.Textwrap, dst.ScopeAll = src.Textwrap, src.ScopeAll
    dst.DispLo, dst.DispHi, dst.Shadow = src.DispLo, src.DispHi, src.Shadow
    dst.Autosave, dst.Cmdline, dst.ColptrOn, dst.Hex = src.Autosave, src.Cmdline, src.ColptrOn, src.Hex
    dst.Lastlorc, dst.Mask, dst.SynonymOff = src.Lastlorc, src.Mask, src.SynonymOff
    dst.Stream, dst.Filler = src.Stream, src.Filler
    dst.Tabline, dst.TablinePos, dst.Tofeof = src.Tabline, src.TablinePos, src.Tofeof
    dst.Colors = nil
    if src.Colors != nil {
        dst.Colors = editor.CopyColors(src.Colors)
    }
    // the no-effect options PRESERVE saves that are a view's
    if dst.Misc == nil {
        dst.Misc = map[string]string{}
    }
    for _, k := range []string{"IMAGE", "IMPCMSCP", "MACRO", "NULLS", "SERIAL"} {
        if x, ok := src.Misc[k]; ok {
            dst.Misc[k] = x
        } else {
            delete(dst.Misc, k)
        }
    }
    dst.Tabdisplay, dst.Git, dst.Gitblame = src.Tabdisplay, src.Git, src.Gitblame
    // (this editor's own view options, as TEXTWRAP and IGIT are; not
    // CTLCHAR, which goes with SET RESERVED's lines)
    dst.Autoindent, dst.Gutter = src.Autoindent, src.Gutter
    dst.Showmatch, dst.Spell, dst.SpellLang = src.Showmatch, src.Spell, src.SpellLang
}

func CmdPreserve(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    t := &editor.View{}
    preserveCopy(t, v)
    v.Preserved = t
    return editor.Succeed()
}

func CmdRestore(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    if v.Preserved == nil {
        return editor.Emsg(v, "Nothing has been preserved")
    }
    preserveCopy(v, v.Preserved)
    return editor.Succeed()
}
