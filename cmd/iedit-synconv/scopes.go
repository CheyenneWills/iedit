// Sublime Text's and TextMate's scope names, as IEDIT's classes.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "bufio"
    "os"
    "sort"
    "strings"
)

// scopeMap: scope name prefixes and their classes; the longest prefix
// that a scope name starts with wins.  "none": not colored.
var scopeMap = map[string]string{
    "comment":                             "COMMENT",
    "punctuation.definition.comment":      "COMMENT",
    "string":                              "STRING",
    "punctuation.definition.string":       "STRING",
    "constant.character.escape":           "STRING",
    "constant.numeric":                    "NUMBER",
    "constant.language":                   "BUILTIN",
    "constant.character":                  "STRING",
    "constant.other":                      "BUILTIN",
    "constant":                            "BUILTIN",
    "keyword.operator":                    "none",
    "keyword.control.import":              "PREPROC",
    "keyword.control.directive":           "PREPROC",
    "keyword.control.preprocessor":        "PREPROC",
    "keyword.other.preprocessor":          "PREPROC",
    "meta.preprocessor":                   "PREPROC",
    "punctuation.definition.preprocessor": "PREPROC",
    "punctuation.definition.directive":    "PREPROC",
    "keyword":                             "KEYWORD",
    "storage.type":                        "TYPE",
    "storage.modifier":                    "KEYWORD",
    "storage":                             "KEYWORD",
    "entity.name.function":                "FUNCTION",
    "entity.name.type":                    "TYPE",
    "entity.name.class":                   "TYPE",
    "entity.name.struct":                  "TYPE",
    "entity.name.enum":                    "TYPE",
    "entity.name.label":                   "LABEL",
    "entity.name.tag":                     "KEYWORD",
    "entity.name.section":                 "KEYWORD",
    "entity.name":                         "LABEL",
    "entity.other.attribute-name":         "TYPE",
    "entity.other.inherited-class":        "TYPE",
    "support.function":                    "BUILTIN",
    "support.type":                        "TYPE",
    "support.class":                       "TYPE",
    "support.constant":                    "BUILTIN",
    "support":                             "BUILTIN",
    "variable.function":                   "CALL",
    "variable.language":                   "BUILTIN",
    "variable.parameter":                  "PARAM",
    "variable":                            "none",
    "punctuation":                         "none",
    "markup.heading":                      "KEYWORD",
    "markup.raw":                          "STRING",
    "markup.quote":                        "COMMENT",
    "markup.underline.link":               "STRING",
    "meta":                                "none",
    "invalid":                             "none",
    "source":                              "none",
    "text":                                "none",
}

// classOf is the class for a scope (a Sublime scope may be several
// names, outermost first: the innermost that has a class wins).
func classOf(scope string) string {
    names := strings.Fields(scope)
    for i := len(names) - 1; i >= 0; i-- {
        if c := classOf1(names[i]); c != "" {
            return c
        }
    }
    return ""
}

// classOf1 is the class for one scope name ("" if it has none, as the
// meta. and punctuation. names that only group others).
func classOf1(name string) string {
    best, cls := -1, ""
    for p, c := range scopeMap {
        if (name == p || strings.HasPrefix(name, p+".")) && len(p) > best {
            best, cls = len(p), c
        }
    }
    if cls == "none" {
        return ""
    }
    return cls
}

// readScopeMap adds (or changes) entries from a file of lines "scope
// CLASS" (# starts a comment).
func readScopeMap(name string) error {
    f, err := os.Open(name)
    if err != nil {
        return err
    }
    defer f.Close()
    sc := bufio.NewScanner(f)
    for sc.Scan() {
        l, _, _ := strings.Cut(sc.Text(), "#")
        w := strings.Fields(l)
        if len(w) == 2 {
            scopeMap[w[0]] = w[1]
        }
    }
    return sc.Err()
}

// scopeMapLines is the scope map, for -show-map.
func scopeMapLines() []string {
    var out []string
    for p, c := range scopeMap {
        out = append(out, p+" "+c)
    }
    sort.Strings(out)
    return out
}
