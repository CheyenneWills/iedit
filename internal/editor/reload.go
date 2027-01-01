// RELOAD -- read the file being edited from disk again .
//
//	RELOAD [FORCE]
//
// The file as it is on disk now replaces the lines being edited: after
// it has changed on disk under the editor, say.  With changes not saved
// it is refused unless FORCE is given, which drops them.  It is one
// change, and UNDO takes it back -- unless the file's character set
// changed (now Latin-1, or with more characters other than ASCII than
// the editor had room for), when it is read as if anew and UNDO cannot
// go back past it.  Afterward the file is as on disk: no changes, the
// journal begun again, the "changed on disk" notice gone.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

// ReloadDecode is lines raws as the editor holds them with character set
// c; false if one of them does not fit it without loss (c is then left
// as it was).
func ReloadDecode(v *View, c *Codec, raws []string) ([]string, bool) {
    saved, enc, dec := c.Nextb, map[string]byte{}, map[byte]string{}
    for k, x := range c.Enc {
        enc[k] = x
    }
    for k, x := range c.Dec {
        dec[k] = x
    }
    out := make([]string, 0, len(raws))
    for _, r := range raws {
        t, ok := DecodeLine(c, r)
        if !ok || (c.Kind == "UTF8" && !Utf8Valid(r)) {
            c.Nextb, c.Enc, c.Dec = saved, enc, dec
            return nil, false
        }
        out = append(out, TabExpand(v, t))
    }
    return out, true
}
