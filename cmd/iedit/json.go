// JSON, for language servers and their configuration files.
//
// An object is a map (keys strings), an array a slice, a string a string
// of UTF-8 bytes, a number an int or float64; true and false are JBool,
// and null is nil.
//
// jsonDecode also takes // and /* */ comments and a comma before a
// closing bracket or brace, as settings files written for other editors
// have them.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "sort"
    "strconv"
    "strings"
)

// JBool is a JSON true or false.
type JBool bool

// JObj is a JSON object.
type JObj = map[string]interface{}

// JArr is a JSON array.
type JArr = []interface{}

// jsonEncode is the JSON text for x.
func jsonEncode(x interface{}) string {
    switch t := x.(type) {
    case nil:
        return "null"
    case JBool:
        if t {
            return "true"
        }
        return "false"
    case bool:
        if t {
            return "true"
        }
        return "false"
    case int:
        return itoa(t)
    case float64:
        // (a whole one keeps a point, so that it reads back as a float:
        // -0.0 stays -0.0)
        f := strconv.FormatFloat(t, 'g', -1, 64)
        if !strings.ContainsAny(f, ".eEnN") {
            f += ".0"
        }
        return f
    case string:
        return jsonString(t)
    case JArr:
        var b strings.Builder
        b.WriteString("[")
        for i, k := range t {
            if i > 0 {
                b.WriteString(",")
            }
            b.WriteString(jsonEncode(k))
        }
        b.WriteString("]")
        return b.String()
    case JObj:
        ks := make([]string, 0, len(t))
        for k := range t {
            ks = append(ks, k)
        }
        sort.Strings(ks)
        var b strings.Builder
        b.WriteString("{")
        for i, k := range ks {
            if i > 0 {
                b.WriteString(",")
            }
            b.WriteString(jsonString(k) + ":" + jsonEncode(t[k]))
        }
        b.WriteString("}")
        return b.String()
    }
    panic("json_encode: unknown value")
}

// jsonString is s as a JSON string (UTF-8 bytes go as they are).
func jsonString(s string) string {
    const hex = "0123456789abcdef"
    var r strings.Builder
    r.WriteByte('"')
    for i := 0; i < len(s); i++ {
        c := s[i]
        switch {
        case c == '"':
            r.WriteString("\\\"")
        case c == '\\':
            r.WriteString("\\\\")
        case c == '\n':
            r.WriteString("\\n")
        case c == '\r':
            r.WriteString("\\r")
        case c == '\t':
            r.WriteString("\\t")
        case c < 32:
            r.WriteString("\\u00" + string([]byte{hex[c/16], hex[c%16]}))
        default:
            r.WriteByte(c)
        }
    }
    r.WriteByte('"')
    return r.String()
}

// jsonDecode is the value JSON text s holds.
func jsonDecode(s string) (interface{}, bool) { return jsonDecodeB(s, false) }

// jsonDecodeB is jsonDecode; with bytes, an escape \udc80..\udcff on
// its own is the byte 80..ff (the macros' way of sending bytes that are
// not UTF-8, as Python's surrogateescape does: macro.go).
func jsonDecodeB(s string, bytes bool) (interface{}, bool) {
    sc := scan(s)
    x, ok := jsonValueB(sc, bytes)
    if !ok {
        return nil, false
    }
    jsonSpace(sc)
    if !sc.AtEnd() {
        return nil, false
    }
    return x, true
}

// jsonValueB scans one JSON value (object, array, string, number, true,
// false or null) from sc; bytes: strings' \udcXX escapes are kept as the
// raw bytes they stand for (as a macro sends text not in UTF-8).
func jsonValueB(sc *Scanner, bytes bool) (interface{}, bool) {
    jsonSpace(sc)
    if sc.Match("{") {
        x := JObj{}
        for {
            jsonSpace(sc)
            if sc.Match("}") {
                return x, true
            }
            k, ok := jsonStrB(sc, bytes)
            if !ok {
                return nil, false
            }
            jsonSpace(sc)
            if !sc.Match(":") {
                return nil, false
            }
            v, ok := jsonValueB(sc, bytes)
            if !ok {
                return nil, false
            }
            x[k] = v
            jsonSpace(sc)
            if sc.Match(",") {
                continue
            }
            if sc.Match("}") {
                return x, true
            }
            return nil, false
        }
    }
    if sc.Match("[") {
        x := JArr{}
        for {
            jsonSpace(sc)
            if sc.Match("]") {
                return x, true
            }
            v, ok := jsonValueB(sc, bytes)
            if !ok {
                return nil, false
            }
            x = append(x, v)
            jsonSpace(sc)
            if sc.Match(",") {
                continue
            }
            if sc.Match("]") {
                return x, true
            }
            return nil, false
        }
    }
    if sc.Peek() == '"' {
        return jsonStrB(sc, bytes)
    }
    if sc.Match("true") {
        return JBool(true), true
    }
    if sc.Match("false") {
        return JBool(false), true
    }
    if sc.Match("null") {
        return nil, true
    }
    return jsonNumber(sc)
}

// jsonSpace skips blanks and comments.
func jsonSpace(sc *Scanner) {
    for {
        sc.Many(cs(" \t\r\n"))
        if sc.Match("//") {
            sc.UptoOrEnd(cs("\n"))
        } else if sc.Match("/*") {
            if p := find("*/", sc.S, sc.Pos); p > 0 {
                sc.Tab(p + 2)
            } else {
                sc.TabEnd()
            }
        } else {
            return
        }
    }
}

// jsonStrB scans a JSON string from sc, its escapes undone; bytes as for
// jsonValueB.
func jsonStrB(sc *Scanner, bytes bool) (string, bool) {
    if !sc.Match("\"") {
        return "", false
    }
    var r strings.Builder
    stop := cs("\"\\").Not()
    for {
        t, _ := sc.Many(stop)
        r.WriteString(t)
        if sc.Match("\"") {
            return r.String(), true
        }
        if !sc.Match("\\") {
            return "", false
        }
        c, ok := sc.Move(1)
        if !ok {
            return "", false
        }
        switch c {
        case "n":
            r.WriteString("\n")
        case "t":
            r.WriteString("\t")
        case "r":
            r.WriteString("\r")
        case "b":
            r.WriteString("\b")
        case "f":
            r.WriteString("\f")
        case "u":
            n, ok := jsonHex4(sc)
            if !ok {
                return "", false
            }
            // (a surrogate pair is one character; a surrogate alone is
            // none, and is U+FFFD)
            if 0xD800 <= n && n <= 0xDBFF {
                p := sc.Pos
                if sc.Match("\\u") {
                    if m, ok := jsonHex4(sc); ok && 0xDC00 <= m && m <= 0xDFFF {
                        n = 0x10000 + (n-0xD800)*1024 + (m - 0xDC00)
                    } else {
                        sc.Pos = p
                    }
                }
            }
            if bytes && 0xDC80 <= n && n <= 0xDCFF {
                r.WriteByte(byte(n - 0xDC00))
                continue
            }
            if 0xD800 <= n && n <= 0xDFFF {
                n = 0xFFFD
            }
            r.WriteString(utf8Encode(n))
        default:
            r.WriteString(c)
        }
    }
}

// jsonHex4 is the four hexadecimal digits of a \u escape (nothing else).
func jsonHex4(sc *Scanner) (int, bool) {
    h, ok := sc.Move(4)
    if !ok || len(h) != 4 || !allIn(csHex, h) {
        return 0, false
    }
    n, ok := integer("16r" + h)
    return n, ok
}

// jsonNumber scans a JSON number from sc: an int if it is whole, else a
// float64.
func jsonNumber(sc *Scanner) (interface{}, bool) {
    s, ok := sc.Many(cs("-+.eE").Union(csDigits))
    if !ok {
        return nil, false
    }
    if strings.ContainsAny(s, ".eE") {
        f, err := strconv.ParseFloat(s, 64)
        if err != nil {
            return nil, false
        }
        return f, true
    }
    n, ok := integer(s)
    if !ok {
        return nil, false
    }
    return n, true
}

// jsonGet is the value of key path p ("a.b.c") in object x.
func jsonGet(x interface{}, p string) (interface{}, bool) {
    for _, k := range strings.Split(p, ".") {
        o, ok := x.(JObj)
        if !ok {
            return nil, false
        }
        x, ok = o[k]
        if !ok || x == nil {
            return nil, false
        }
    }
    return x, true
}

// jsonNest makes an object with keys like "a.b.c" into nested objects.
func jsonNest(x interface{}) interface{} {
    o, ok := x.(JObj)
    if !ok {
        return x
    }
    // (in the order of the keys, and objects merged, so that "a": {...}
    // and "a.b" come out the same every time)
    keys := make([]string, 0, len(o))
    for k := range o {
        keys = append(keys, k)
    }
    sort.Strings(keys)
    r := JObj{}
    for _, k := range keys {
        t := r
        parts := strings.Split(k, ".")
        for _, p := range parts[:len(parts)-1] {
            sub, ok := t[p].(JObj)
            if !ok {
                sub = JObj{}
                t[p] = sub
            }
            t = sub
        }
        last := parts[len(parts)-1]
        val := jsonNest(o[k])
        if a, ok := t[last].(JObj); ok {
            if b, ok := val.(JObj); ok {
                jsonMerge(a, b)
                continue
            }
        }
        t[last] = val
    }
    return r
}

// jsonMerge puts object b's keys into a, merging objects in both.
func jsonMerge(a, b JObj) {
    for k, x := range b {
        if ao, ok := a[k].(JObj); ok {
            if bo, ok := x.(JObj); ok {
                jsonMerge(ao, bo)
                continue
            }
        }
        a[k] = x
    }
}

// jInt is x as an int.
func jInt(x interface{}) (int, bool) {
    switch t := x.(type) {
    case int:
        return t, true
    case float64:
        return int(t), true
    }
    return 0, false
}

// jStr is x as a string.
func jStr(x interface{}) (string, bool) {
    s, ok := x.(string)
    return s, ok
}
