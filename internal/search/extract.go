package search

// What of the files of a version is indexed. body is what a reader sees, code
// the strings of scripts: agents often render a page from data in JavaScript.

import (
	"html"
	"path"
	"strings"
)

// indexed reports whether the file has text that is searched.
func indexed(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm", ".md", ".tsx", ".jsx":
		return true
	}
	return false
}

// extract appends the text of one file to body and code. It reads any input to
// its end, well formed or not.
func extract(name, src string, body, code *strings.Builder) {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		extractHTML(src, body, code)
	case ".md":
		emit(body, src)
	case ".tsx", ".jsx":
		scanScript(src, true, body, code)
	}
}

// emit appends a piece of text, apart from the one before.
func emit(b *strings.Builder, s string) {
	if s = strings.TrimSpace(s); s == "" {
		return
	}
	if b.Len() > 0 {
		b.WriteByte(' ')
	}
	b.WriteString(s)
}

// extractHTML strips the tags: comments, attributes and styles are dropped, the
// content of scripts goes through scanScript.
func extractHTML(src string, body, code *strings.Builder) {
	var text strings.Builder // text not yet in body
	flush := func() {
		emit(body, strings.Join(strings.Fields(html.UnescapeString(text.String())), " "))
		text.Reset()
	}
	for i := 0; i < len(src); {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			text.WriteString(src[i:])
			break
		}
		text.WriteString(src[i : i+lt])
		i += lt
		name, end, ok := tagAt(src, i)
		if !ok { // a "<" that is only text
			text.WriteByte('<')
			i++
			continue
		}
		i = end
		// Inline tags do not split a word.
		if !inline[name] {
			text.WriteByte(' ')
		}
		if name != "script" && name != "style" {
			continue
		}
		n := closing(src[i:], name)
		if name == "script" {
			scanScript(src[i:i+n], false, body, code)
		}
		i += n
	}
	flush()
}

var inline = map[string]bool{
	"a": true, "abbr": true, "b": true, "code": true, "em": true, "i": true, "mark": true,
	"small": true, "span": true, "strong": true, "sub": true, "sup": true, "u": true,
}

// tagAt reads the tag, comment or declaration at src[i], a "<". name is that of
// an opening tag, lower-cased, a closing one of an inline element, or "". end is
// past it, the end of src if it is not closed.
func tagAt(src string, i int) (name string, end int, ok bool) {
	rest := src[i+1:]
	if rest == "" {
		return "", 0, false
	}
	if strings.HasPrefix(rest, "!--") {
		if n := strings.Index(rest[3:], "-->"); n >= 0 {
			return "", i + 1 + 3 + n + 3, true
		}
		return "", len(src), true
	}
	c := rest[0]
	closingTag := c == '/'
	start := 0
	if closingTag {
		start = 1
	}
	n := start
	for n < len(rest) && (isLetter(rest[n]) || n > start && (rest[n] >= '0' && rest[n] <= '9' || rest[n] == '-')) {
		n++
	}
	if n == start && c != '!' && c != '?' && !closingTag {
		return "", 0, false
	}
	name = strings.ToLower(rest[start:n])
	if closingTag && !inline[name] {
		name = ""
	}
	// To the ">" that is not inside a quoted attribute value.
	var quote byte
	var last byte // the last byte that is not space
	for j := i + 1 + n; j < len(src); j++ {
		switch b := src[j]; {
		case quote != 0:
			if b == quote {
				quote = 0
			}
		case (b == '"' || b == '\'') && last == '=':
			quote, last = b, b
		case b == '>':
			return name, j + 1, true
		case b != ' ' && b != '\t' && b != '\n' && b != '\r':
			last = b
		}
	}
	return name, len(src), true
}

func isLetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

// closing returns the length of the content of a script or style element: up to
// its end tag, or all of s.
func closing(s, name string) int {
	for i := 0; ; {
		n := strings.Index(s[i:], "</")
		if n < 0 {
			return len(s)
		}
		i += n
		if after := i + 2; len(s)-after >= len(name) && strings.EqualFold(s[after:after+len(name)], name) {
			return i
		}
		i += 2
	}
}
