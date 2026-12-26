package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Limits of a query and of a snippet, in runes.
const (
	maxQueryRunes = 500
	maxTerms      = 16
	snippetBefore = 40
	snippetRunes  = 160
)

// Hit is a piece of the text of one artifact found.
type Hit struct {
	ArtifactID string `json:"artifactId"`
	// Snippet is a piece of the description or the content around a match, in
	// parts to be shown as text; never null.
	Snippet []Part `json:"snippet"`
}

// Part is a piece of a snippet, a match or what is around one.
type Part struct {
	Text  string `json:"text"`
	Match bool   `json:"match"`
}

// Search returns the artifacts in use that have every word of query, the last
// word also as the beginning of one. Case and diacritics do not matter, but for
// a query with diacritics those that have them as typed come first; then title
// counts more than description and tags, those more than text, and that more
// than code. Only those in folder or in a folder under it are searched, all for
// folder 0. At most limit ids are returned, all for limit <= 0. A query without
// a letter or digit finds nothing.
func (x *Index) Search(ctx context.Context, query string, folder int64, limit int) ([]string, error) {
	ids := []string{}
	terms := terms(query)
	if len(terms) == 0 {
		return ids, nil
	}
	quoted := make([]string, len(terms))
	accented := false
	for i, t := range terms {
		f := strings.Map(foldRune, t)
		quoted[i] = `"` + strings.ReplaceAll(f, `"`, `""`) + `"`
		accented = accented || f != strings.Map(unicode.ToLower, t)
	}
	quoted[len(quoted)-1] += "*"

	rows, err := x.lib.DB().QueryContext(ctx, `SELECT d.artifact_id, d.id FROM search_fts
		JOIN search_docs d ON d.id = search_fts.rowid
		JOIN artifacts a ON a.id = d.artifact_id AND a.deleted_at = 0
		WHERE search_fts MATCH ?1 AND (?2 = 0 OR a.folder_id IN (
			WITH RECURSIVE inside (id) AS (
				SELECT ?2 UNION SELECT f.id FROM folders f JOIN inside ON f.parent_id = inside.id)
			SELECT id FROM inside))
		ORDER BY bm25(search_fts, 10.0, 5.0, 2.0, 1.0), a.updated_at DESC, a.id`, strings.Join(quoted, " "), folder)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	type found struct {
		id    string
		row   int64
		exact bool
	}
	var list []found
	for rows.Next() {
		var f found
		if err := rows.Scan(&f.id, &f.row); err != nil {
			return nil, fmt.Errorf("search: %w", err)
		}
		list = append(list, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}

	text := func(row int64) (d document, err error) {
		err = x.lib.DB().QueryRowContext(ctx, "SELECT title, meta, body, code FROM search_docs WHERE id = ?", row).
			Scan(&d.title, &d.meta, &d.body, &d.code)
		return d, err
	}
	if accented {
		exact := needles(terms, unicode.ToLower)
		for i := range list {
			d, err := text(list[i].row)
			if err != nil {
				continue // indexed again meanwhile
			}
			list[i].exact = hasAll(exact, unicode.ToLower, d.title, d.meta, d.body, d.code)
		}
		slices.SortStableFunc(list, func(a, b found) int {
			switch {
			case a.exact == b.exact:
				return 0
			case a.exact:
				return -1
			}
			return 1
		})
	}
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	for _, f := range list {
		ids = append(ids, f.id)
	}
	return ids, ctx.Err()
}

// Snippets returns a piece of the text of each artifact of ids, around a match
// of query. It is apart from Search as it reads and folds all the text of an
// artifact: it is asked only for what is shown. An id that is not indexed is
// left out.
func (x *Index) Snippets(ctx context.Context, query string, ids []string) ([]Hit, error) {
	hits := []Hit{}
	folded := needles(terms(query), foldRune)
	if len(folded) == 0 {
		return hits, nil
	}
	for _, id := range ids {
		var d document
		err := x.lib.DB().QueryRowContext(ctx, "SELECT meta, body, code FROM search_docs WHERE artifact_id = ?", id).
			Scan(&d.meta, &d.body, &d.code)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("search: %w", err)
		}
		hits = append(hits, Hit{ArtifactID: id, Snippet: snippet(folded, d.body, d.code, d.meta)})
	}
	return hits, nil
}

// terms returns the words of a query that have something to search for.
func terms(query string) []string {
	if utf8.RuneCountInString(query) > maxQueryRunes {
		query = string([]rune(query)[:maxQueryRunes])
	}
	query = norm.NFC.String(strings.ToValidUTF8(strings.ReplaceAll(query, "\x00", ""), " "))
	var out []string
	for _, t := range strings.Fields(query) {
		if strings.ContainsFunc(t, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			out = append(out, t)
		}
		if len(out) == maxTerms {
			break
		}
	}
	return out
}

// needle is a term as the tokens to find one after the other.
type needle struct {
	tokens []string
	prefix bool // the last token may be the start of a longer one
}

func needles(terms []string, fold func(rune) rune) []needle {
	out := make([]needle, len(terms))
	for i, t := range terms {
		out[i].tokens = strings.FieldsFunc(strings.Map(fold, t), func(r rune) bool { return !tokenRune(r) })
		out[i].prefix = i == len(terms)-1
	}
	return out
}

// span is a range of runes.
type span struct{ start, end int }

// tokens returns where the tokens of text are.
func tokens(text []rune) []span {
	var out []span
	start := -1
	for i, r := range text {
		switch {
		case tokenRune(r):
			if start < 0 {
				start = i
			}
		case start >= 0:
			out = append(out, span{start, i})
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, span{start, len(text)})
	}
	return out
}

// matchAt returns the range that n covers from token i, if it is there.
func matchAt(text []rune, toks []span, i int, n needle) (span, bool) {
	if len(n.tokens) == 0 || i+len(n.tokens) > len(toks) {
		return span{}, false
	}
	var m span
	for k, want := range n.tokens {
		t := toks[i+k]
		end := t.start
		for _, r := range want {
			if end >= t.end || text[end] != r {
				return span{}, false
			}
			end++
		}
		if end != t.end && !(n.prefix && k == len(n.tokens)-1) {
			return span{}, false
		}
		if k == 0 {
			m.start = t.start
		}
		m.end = end
	}
	return m, true
}

// hasAll reports whether every needle is in one of the texts, as fold makes
// them.
func hasAll(all []needle, fold func(rune) rune, texts ...string) bool {
	missing := slices.Clone(all)
	for _, s := range texts {
		text := []rune(strings.Map(fold, s))
		toks := tokens(text)
		missing = slices.DeleteFunc(missing, func(n needle) bool {
			for i := range toks {
				if _, ok := matchAt(text, toks, i, n); ok {
					return true
				}
			}
			return false
		})
	}
	return len(missing) == 0
}

// snippet cuts a piece around the first match out of the first text that has
// one, else the start of the first that is not empty. The offsets are found
// here: snippet() of FTS5 is quadratic in the number of hits.
func snippet(all []needle, texts ...string) []Part {
	for _, s := range texts {
		original := []rune(s)
		text := []rune(strings.Map(foldRune, s))
		if len(text) != len(original) {
			continue // not NFC: no offsets to trust
		}
		toks := tokens(text)
		for i := range toks {
			for _, n := range all {
				if m, ok := matchAt(text, toks, i, n); ok {
					return cut(all, original, text, m.start)
				}
			}
		}
	}
	for _, s := range []string{texts[len(texts)-1], texts[0]} {
		if s != "" {
			original := []rune(s)
			return cut(nil, original, original, 0)
		}
	}
	return []Part{}
}

// cut returns the runes of original around at, with the matches in that window
// marked.
func cut(all []needle, original, folded []rune, at int) []Part {
	start := max(0, at-snippetBefore)
	// Not in the middle of a word, where a space is near.
	if start > 0 {
		if i := slices.IndexFunc(original[start:at], unicode.IsSpace); i >= 0 {
			start += i + 1
		}
	}
	end := min(len(original), start+snippetRunes)
	if end < len(original) {
		for i := end; i > max(at, end-snippetBefore); i-- {
			if unicode.IsSpace(original[i]) {
				end = i
				break
			}
		}
	}
	window := folded[start:end]
	toks := tokens(window)
	var parts []Part
	add := func(s string, match bool) {
		if s != "" {
			parts = append(parts, Part{Text: s, Match: match})
		}
	}
	done := 0
	if start > 0 {
		add("…", false)
	}
	for i := range toks {
		for _, n := range all {
			m, ok := matchAt(window, toks, i, n)
			if !ok || m.start < done {
				continue
			}
			add(string(original[start+done:start+m.start]), false)
			add(string(original[start+m.start:start+m.end]), true)
			done = m.end
		}
	}
	add(string(original[start+done:end]), false)
	if end < len(original) {
		add("…", false)
	}
	return parts
}
