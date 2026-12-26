package search

// A scanner of JavaScript and JSX that finds the string literals and the JSX
// text. It is no parser: where it guesses wrong, text lands in the other column
// or is missed. It reads any input once; only markup inside a string is read again.

import (
	"html"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	inCode     = iota // JavaScript; a "}" that is not its own ends it
	inTemplate        // a template literal
	inTag             // a JSX tag, after its name
	inChildren        // between the tags of a JSX element
)

type frame struct {
	mode  int
	depth int  // open braces, inCode
	drop  bool // strings here are class names, not text
	close bool // inTag: of a closing tag
}

// scanScript appends the strings of src to code and, when jsx is set, the text
// of its elements to body.
func scanScript(src string, jsx bool, body, code *strings.Builder) {
	stack := []frame{{mode: inCode}}
	var (
		regexValue = true // a value may start here: "/" is a regex, "<" a tag
		noRegex    int    // no regex starts before this, one was not closed
		className  bool   // inTag: the last attribute name was className or class
	)
	literal := func(s string, drop bool) {
		if drop {
			return
		}
		s = unescapeJS(s)
		// Markup in a string, as templates of a page have.
		if strings.IndexByte(s, '<') >= 0 {
			var text, none strings.Builder
			extractHTML(s, &text, &none)
			s = text.String()
		}
		emit(code, s)
	}
	for i := 0; i < len(src); {
		f := &stack[len(stack)-1]
		c := src[i]
		switch f.mode {
		case inTemplate:
			j := i
			for j < len(src) && src[j] != '`' && !strings.HasPrefix(src[j:], "${") {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j, len(src))
			literal(src[i:j], f.drop)
			switch {
			case j == len(src):
				i = j
			case src[j] == '`':
				stack = stack[:len(stack)-1]
				regexValue = false
				i = j + 1
			default:
				stack = append(stack, frame{mode: inCode, drop: f.drop})
				regexValue = true
				i = j + 2
			}

		case inChildren:
			switch c {
			case '{':
				stack = append(stack, frame{mode: inCode, drop: f.drop})
				regexValue = true
				i++
			case '<':
				closingTag := i+1 < len(src) && src[i+1] == '/'
				i++
				if closingTag {
					i++
				}
				for i < len(src) && nameByte(src[i]) {
					i++
				}
				stack = append(stack, frame{mode: inTag, drop: f.drop, close: closingTag})
				className = false
			default:
				n := strings.IndexAny(src[i:], "<{")
				if n < 0 {
					n = len(src) - i
				}
				emit(body, strings.Join(strings.Fields(html.UnescapeString(src[i:i+n])), " "))
				i += n
			}

		case inTag:
			switch {
			case c == '>':
				closingTag := f.close
				stack = stack[:len(stack)-1]
				if closingTag {
					// The element ends: leave its children.
					if top := len(stack) - 1; stack[top].mode == inChildren {
						stack = stack[:top]
					}
					regexValue = false
				} else {
					stack = append(stack, frame{mode: inChildren, drop: stack[len(stack)-1].drop})
				}
				i++
			case c == '/' && i+1 < len(src) && src[i+1] == '>':
				stack = stack[:len(stack)-1]
				regexValue = false
				i += 2
			case c == '"' || c == '\'':
				n := strings.IndexByte(src[i+1:], c)
				if n < 0 {
					n = len(src) - i - 1
				}
				if !f.drop && !className {
					emit(code, html.UnescapeString(src[i+1:i+1+n]))
				}
				i += n + 2
			case c == '{':
				stack = append(stack, frame{mode: inCode, drop: f.drop || className})
				regexValue = true
				i++
			case nameByte(c):
				j := i
				for j < len(src) && nameByte(src[j]) {
					j++
				}
				className = src[i:j] == "className" || src[i:j] == "class"
				i = j
			default:
				i++
			}

		default: // inCode
			switch {
			case c == '"' || c == '\'':
				j := i + 1
				for j < len(src) && src[j] != c && src[j] != '\n' {
					if src[j] == '\\' {
						j++
					}
					j++
				}
				// One not closed on its line is dropped.
				if j < len(src) && src[j] == c {
					literal(src[i+1:j], f.drop)
					j++
				}
				i = min(j, len(src))
				regexValue = false
			case c == '`':
				stack = append(stack, frame{mode: inTemplate, drop: f.drop})
				i++
			case strings.HasPrefix(src[i:], "//"):
				n := strings.IndexByte(src[i:], '\n')
				if n < 0 {
					n = len(src) - i
				}
				i += n
			case strings.HasPrefix(src[i:], "/*"):
				n := strings.Index(src[i+2:], "*/")
				if n < 0 {
					return
				}
				i += n + 4
			case c == '/' && regexValue && i >= noRegex:
				end, closed := regexEnd(src, i)
				if closed {
					i, regexValue = end, false
				} else {
					noRegex = end
					i++
				}
			case c == '{':
				f.depth++
				regexValue = true
				i++
			case c == '}':
				if f.depth > 0 {
					f.depth--
				} else if len(stack) > 1 {
					stack = stack[:len(stack)-1]
				}
				regexValue = true
				i++
			case c == '<' && jsx && regexValue && opensTag(src[i+1:]):
				i++
				for i < len(src) && nameByte(src[i]) {
					i++
				}
				stack = append(stack, frame{mode: inTag, drop: f.drop})
				className = false
			case nameByte(c) && c != '-' && c != ':' && c != '.': // those are operators here
				j := i
				for j < len(src) && nameByte(src[j]) && src[j] != '-' && src[j] != ':' {
					j++
				}
				switch src[i:j] {
				case "return", "default", "yield", "await", "case", "else", "do", "of", "in", "typeof":
					regexValue = true
				default:
					regexValue = false
				}
				i = j
			case c == ')' || c == ']':
				regexValue = false
				i++
			case c == ' ' || c == '\t' || c == '\r' || c == '\n':
				i++
			default:
				regexValue = true
				i++
			}
		}
	}
}

// nameByte reports a byte of an identifier or of a JSX tag or attribute name.
func nameByte(b byte) bool {
	return isLetter(b) || b >= '0' && b <= '9' || b == '_' || b == '$' || b == '-' || b == '.' || b == ':' || b >= utf8.RuneSelf
}

// opensTag reports whether what follows a "<" is a JSX tag or fragment, and not
// the type parameters of a generic arrow function, "<T,>" or "<T extends U>".
func opensTag(s string) bool {
	if strings.HasPrefix(s, ">") {
		return true
	}
	if s == "" || !isLetter(s[0]) {
		return false
	}
	i := 0
	for i < len(s) && nameByte(s[i]) {
		i++
	}
	rest := strings.TrimLeft(s[i:min(len(s), i+64)], " \t\r\n")
	return !strings.HasPrefix(rest, ",") && !strings.HasPrefix(rest, "extends ")
}

// regexEnd returns where the regex literal at src[i] ends and true, or the end
// of its line and false.
func regexEnd(src string, i int) (int, bool) {
	class := false
	for j := i + 1; j < len(src); j++ {
		switch src[j] {
		case '\\':
			j++
		case '[':
			class = true
		case ']':
			class = false
		case '/':
			if !class {
				return j + 1, true
			}
		case '\n':
			return j, false
		}
	}
	return len(src), false
}

// unescapeJS resolves the escapes of a string literal: data written by a
// program often has its accented letters as \u escapes.
func unescapeJS(s string) string {
	if strings.IndexByte(s, '\\') < 0 {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		hex := ""
		switch s[i] {
		case 'n', 'r', 't', 'b', 'f', 'v', '\n':
			b.WriteByte(' ')
			continue
		case 'x':
			hex = s[i+1 : min(len(s), i+3)]
			if len(hex) == 2 {
				i += 2
			}
		case 'u':
			if rest := s[i+1:]; strings.HasPrefix(rest, "{") {
				if n := strings.IndexByte(rest[:min(len(rest), 8)], '}'); n > 0 {
					hex = rest[1:n]
					i += n + 1
				}
			} else if len(rest) >= 4 {
				hex = rest[:4]
				i += 4
			}
		default:
			b.WriteByte(s[i])
			continue
		}
		if r, err := strconv.ParseUint(hex, 16, 32); err == nil {
			b.WriteRune(rune(r))
		}
	}
	// A pair of surrogates written as two escapes is lost, not broken text.
	return strings.ToValidUTF8(b.String(), " ")
}
