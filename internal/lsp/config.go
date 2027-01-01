// Language server configurations: lsp/*.conf on the configuration path.

package lsp

import (
    "os"
    "sort"
    "strings"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

// Configurations

// lspConfs is the configurations in the lsp directories of the
// configuration path (the first of a name wins).
func lspConfs() []*Conf {
    t := map[string]*Conf{}
    var order []*Conf
    for _, d0 := range config.ConfigPath() {
        d := d0 + "/lsp"
        names := utils.DirFiles(d)
        sort.Strings(names)
        for _, f := range names {
            if !strings.HasSuffix(f, ".json") || len(f) <= 5 {
                continue
            }
            name := f[:len(f)-5]
            if t[name] != nil {
                continue
            }
            if c, ok := ReadConf(name, d+"/"+f); ok {
                t[name] = c
                order = append(order, c)
            }
        }
    }
    return order
}

// ReadConf is the configuration in file path.
func ReadConf(name, path string) (*Conf, bool) {
    data, err := os.ReadFile(path)
    if err != nil {
        return nil, false
    }
    x, ok := utils.JsonDecode(string(data))
    o := JObj(x)
    if !ok || o == nil {
        lspNote("Not a JSON object: " + path)
        return nil, false
    }
    c := &Conf{Name: name, Exts: map[string]bool{}}
    switch cmd := o["command"].(type) {
    case utils.JArr:
        for _, a := range cmd {
            s, ok := utils.JStr(a)
            if !ok {
                lspNote("A command word that is not a string in " + path)
                return nil, false
            }
            c.Command = append(c.Command, s)
        }
    case string:
        c.Command = []string{cmd}
    }
    if len(c.Command) == 0 {
        lspNote("No command in " + path)
        return nil, false
    }
    for _, e := range jArr(o["extensions"]) {
        if s, ok := utils.JStr(e); ok {
            c.Exts[s] = true
        }
    }
    c.Langid = o["languageId"]
    if c.Langid == nil {
        c.Langid = name
    }
    c.roots = []string{".git"}
    if r := jArr(o["rootMarkers"]); r != nil {
        c.roots = nil
        for _, x := range r {
            if s, ok := utils.JStr(x); ok {
                c.roots = append(c.roots, s)
            }
        }
    }
    if o["initializationOptions"] != nil {
        c.initopts = utils.JsonNest(o["initializationOptions"])
    }
    if o["settings"] != nil {
        c.Settings = utils.JsonNest(o["settings"])
    }
    return c, true
}

// lspConfFor is the configuration for file name.
func lspConfFor(name string) (*Conf, bool) {
    ext, ok := FileExt(name)
    if !ok {
        return nil, false
    }
    for _, c := range lspConfs() {
        if c.Exts[ext] {
            return c, true
        }
    }
    return nil, false
}

// FileExt is the extension of file name (after its last dot).
func FileExt(name string) (string, bool) {
    b := name[strings.LastIndex(name, "/")+1:]
    j := strings.LastIndex(b, ".")
    if j < 0 {
        return "", false
    }
    return b[j+1:], true
}

// lspNote is a message to show at the next attention.
func lspNote(s string) {
    var v *editor.View
    if screen.CurScr >= 1 && screen.CurScr <= len(editor.Screens) {
        v = editor.Screens[screen.CurScr-1].View
    } else if len(editor.Ring) > 0 {
        v = editor.Ring[0]
    }
    if v != nil {
        editor.MsgUTF8(v, s) // (what a server or its configuration says: UTF-8)
    }
}
