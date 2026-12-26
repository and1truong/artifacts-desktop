package search

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"devtools/artifacts/internal/library"
)

var ctx = context.Background()

func setUp(t *testing.T) (*library.Library, *Index) {
	t.Helper()
	l, err := library.Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, New(l)
}

// files writes files into a temp dir and returns what to import: the one file,
// or the dir of several.
func files(t *testing.T, content map[string]string) []string {
	t.Helper()
	dir := t.TempDir()
	var last string
	for name, text := range content {
		last = filepath.Join(dir, name)
		if err := os.WriteFile(last, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if len(content) == 1 {
		return []string{last}
	}
	return []string{dir}
}

func add(t *testing.T, l *library.Library, x *Index, req library.New, content map[string]string) library.Artifact {
	t.Helper()
	req.Paths, req.Author = files(t, content), library.AuthorUser
	a, _, err := l.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	update(t, x, a.ID)
	return a
}

func update(t *testing.T, x *Index, id string) {
	t.Helper()
	if err := x.Update(ctx, id); err != nil {
		t.Fatal(err)
	}
}

func search(t *testing.T, x *Index, query string) []Hit {
	t.Helper()
	found, err := x.Search(ctx, query, 0, 0)
	if err != nil {
		t.Fatalf("%q: %v", query, err)
	}
	hits, err := x.Snippets(ctx, query, found)
	if err != nil || len(hits) != len(found) {
		t.Fatalf("%q: snippets of %v: %v, %v", query, found, hits, err)
	}
	return hits
}

func ids(t *testing.T, x *Index, query string) []string {
	t.Helper()
	out := []string{}
	for _, h := range search(t, x, query) {
		out = append(out, h.ArtifactID)
	}
	return out
}

func wantIDs(t *testing.T, x *Index, query string, want ...string) {
	t.Helper()
	if got := ids(t, x, query); !slices.Equal(got, want) {
		t.Errorf("search %q = %v, want %v", query, got, want)
	}
}

func marked(parts []Part) []string {
	var out []string
	for _, p := range parts {
		if p.Match {
			out = append(out, p.Text)
		}
	}
	return out
}

func TestFold(t *testing.T) {
	for in, want := range map[string]string{
		"Đường dẫn":                  "duong dan",
		norm.NFD.String("Đường dẫn"): "duong dan",
		"ỆẾỌ 한 İ":                    "eeo 한 i",
		"q\u0301":                    "q\u0301",
	} {
		got := Fold(in)
		if got != want {
			t.Errorf("Fold(%q) = %q, want %q", in, got, want)
		}
		if n, m := utf8.RuneCountInString(got), utf8.RuneCountInString(norm.NFC.String(in)); n != m {
			t.Errorf("Fold(%q) has %d runes, its NFC %d", in, n, m)
		}
	}
}

func TestExtract(t *testing.T) {
	for _, c := range []struct {
		name, src  string
		body, code []string
		not        []string
	}{
		{"a.html", `<!doctype html><!-- hidden --><style>.x{color:red}</style><h1 title="a>b">Head&amp;line</h1>` +
			`<p>wo<b>rd</b></p><p>1 < 2</p><script>// don't
			const d = ["\u0111\u01b0\u1eddng", 'two', ` + "`<li>${x} item ${'in'}</li>`" + `]; s.replace(/"/g, "")</script>`,
			[]string{"Head&line", "word", "1 < 2"}, []string{"đường", "two", "item", "in"},
			[]string{"hidden", "color", "a>b", "const", "<li>", "don"}},
		{"a.HTM", "<p>a<p unclosed='", []string{"a"}, nil, []string{"unclosed"}},
		{"a.md", "# Title\n`code`", []string{"# Title", "`code`"}, nil, nil},
		{"a.tsx", `import x from "lib"
			const f = <T,>(v: T) => v; const s = useState<string>("state")
			export default function App() {
				if (a < b) return <></>
				return (<div className="p-4 mono" id={'ident'}>
					<h2 class={cn("big", on && "wide")}>Visible text, don't {name} stop</h2>
					<Card label="labelled" render={() => <em>nested</em>}/> after
					{open ? null : <i>otherwise</i>}
				</div>)
			}
			const z = "tail"`,
			[]string{"Visible text, don't", "stop", "nested", "after", "otherwise"},
			[]string{"lib", "state", "ident", "labelled", "tail"},
			[]string{"p-4", "mono", "big", "wide", "className", "useState"}},
	} {
		var body, code strings.Builder
		extract(c.name, c.src, &body, &code)
		for _, want := range c.body {
			if !strings.Contains(body.String(), want) {
				t.Errorf("%s: body %q lacks %q", c.name, body.String(), want)
			}
		}
		for _, want := range c.code {
			if !strings.Contains(code.String(), want) {
				t.Errorf("%s: code %q lacks %q", c.name, code.String(), want)
			}
		}
		for _, not := range c.not {
			if all := body.String() + "|" + code.String(); strings.Contains(all, not) {
				t.Errorf("%s: %q has %q", c.name, all, not)
			}
		}
	}
}

func TestHostileInputEnds(t *testing.T) {
	const size = maxFileBytes
	repeat := func(s string) string { return strings.Repeat(s, size/len(s)) }
	start := time.Now()
	for _, src := range []string{
		repeat("<"), repeat("<a "), repeat("<a x='"), repeat("<!--"), repeat("</"), repeat("<script>"),
		"<p " + repeat("a") + "=\"" + repeat("b"), "<script>" + repeat("(/["), "<script>" + repeat("`${"),
		"<script>" + repeat("'\\"), "<script>" + repeat("/*"), repeat("&amp"), repeat("\xff<"),
		repeat("x=<a b={"), repeat("(<a>{"), repeat("=<a>"), repeat("\\u{"),
	} {
		for _, name := range []string{"a.html", "a.tsx"} {
			var body, code strings.Builder
			extract(name, src, &body, &code)
			if n := body.Len() + code.Len(); n > 3*len(src) {
				t.Errorf("%s %.20q: %d bytes out of %d", name, src, n, len(src))
			}
		}
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestSearchFolding(t *testing.T) {
	l, x := setUp(t)
	a := add(t, l, x, library.New{Title: "Bản đồ"}, map[string]string{
		"page.html": "<p>Xem thêm: " + norm.NFD.String("Đường dẫn") + " đến đích.</p>",
	})
	for _, q := range []string{"duong dan", "Đường Dẫn", "duo", norm.NFD.String("đườ"), "ban do", `duong "dan`} {
		wantIDs(t, x, q, a.ID)
	}
	hit := search(t, x, "duong dan")[0]
	if got := marked(hit.Snippet); !slices.Equal(got, []string{"Đường", "dẫn"}) {
		t.Errorf("matches %q", got)
	}
	if got := marked(search(t, x, "duo")[0].Snippet); !slices.Equal(got, []string{"Đườ"}) {
		t.Errorf("prefix matches %q", got)
	}
	// Only the last word is a prefix.
	wantIDs(t, x, "duo dan")
	for _, q := range []string{"", "  ", `"`, "*", "- ^ :", "\x00"} {
		wantIDs(t, x, q)
	}
	for _, q := range []string{"NEAR(", `a" OR "b`, "du\x00ong*", "title:x AND", "(", strings.Repeat("x ", 1000)} {
		search(t, x, q)
	}
}

func TestRanking(t *testing.T) {
	l, x := setUp(t)
	page := func(text string) map[string]string { return map[string]string{"page.html": text} }
	code := add(t, l, x, library.New{Title: "one"}, page("<script>x('zebra')</script>"))
	body := add(t, l, x, library.New{Title: "two"}, page("<p>zebra</p>"))
	meta := add(t, l, x, library.New{Title: "three", Tags: []string{"zebra"}}, page("<p>none</p>"))
	title := add(t, l, x, library.New{Title: "Zebra"}, page("<p>none</p>"))
	wantIDs(t, x, "zebra", title.ID, meta.ID, body.ID, code.ID)
	if hits, err := x.Search(ctx, "zebra", 0, 2); err != nil || len(hits) != 2 {
		t.Errorf("limit: %v, %v", hits, err)
	}
	plain := add(t, l, x, library.New{Title: "ma"}, page("<p>none</p>"))
	exact := add(t, l, x, library.New{Title: "four"}, page("<p>má</p>"))
	wantIDs(t, x, "ma", plain.ID, exact.ID)
	wantIDs(t, x, "má", exact.ID, plain.ID)
}

func TestFollowsTheLibrary(t *testing.T) {
	l, x := setUp(t)
	a := add(t, l, x, library.New{Title: "Notes", Description: "about herons"}, map[string]string{
		"index.html": "<p>alpha</p>",
		"more.md":    "bravo",
		"data.js":    `"charlie"`,
	})
	wantIDs(t, x, "alpha", a.ID)
	wantIDs(t, x, "bravo", a.ID)
	wantIDs(t, x, "charlie")
	if got := marked(search(t, x, "herons")[0].Snippet); !slices.Equal(got, []string{"herons"}) {
		t.Errorf("description matches %q", got)
	}
	if got := search(t, x, "notes")[0].Snippet; len(got) == 0 || got[0].Text != "about herons" {
		t.Errorf("snippet of a title hit: %v", got)
	}

	// A new version replaces the text of the one before.
	if _, _, err := l.Revise(ctx, a.ID, library.Revision{
		Paths: files(t, map[string]string{"index.html": "<p>delta</p>"}), Author: library.AuthorUser,
	}); err != nil {
		t.Fatal(err)
	}
	update(t, x, a.ID)
	wantIDs(t, x, "delta", a.ID)
	wantIDs(t, x, "alpha")

	title := "Renamed"
	if _, err := l.Update(ctx, a.ID, library.Patch{Title: &title}); err != nil {
		t.Fatal(err)
	}
	update(t, x, a.ID)
	wantIDs(t, x, "renamed", a.ID)
	wantIDs(t, x, "delta", a.ID)
	wantIDs(t, x, "notes")

	if _, err := l.Trash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	wantIDs(t, x, "delta")
	if err := l.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	update(t, x, a.ID)
	var rows int
	if err := l.DB().QueryRow("SELECT (SELECT count(*) FROM search_docs) + (SELECT count(*) FROM search_fts)").Scan(&rows); err != nil || rows != 0 {
		t.Errorf("%d rows left, %v", rows, err)
	}
}

func TestSync(t *testing.T) {
	l, x := setUp(t)
	a, _, err := l.Create(ctx, library.New{Paths: files(t, map[string]string{"a.md": "echo"}), Author: library.AuthorUser})
	if err != nil {
		t.Fatal(err)
	}
	sync := func() {
		t.Helper()
		if err := x.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	wantIDs(t, x, "echo", a.ID)

	// Up to date: the files are not read again.
	if err := os.WriteFile(filepath.Join(l.VersionDir(a.ID, 1), a.Entry), []byte("foxtrot"), 0o600); err != nil {
		t.Fatal(err)
	}
	sync()
	wantIDs(t, x, "echo", a.ID)

	// Another index version: they are.
	if _, err := l.DB().Exec("UPDATE app_settings SET value = '0' WHERE name = 'index_version'"); err != nil {
		t.Fatal(err)
	}
	sync()
	wantIDs(t, x, "foxtrot", a.ID)
	wantIDs(t, x, "echo")
}

func TestUnreadableFiles(t *testing.T) {
	l, x := setUp(t)
	a := add(t, l, x, library.New{Title: "golf"}, map[string]string{"a.md": "hotel"})
	dir := l.VersionDir(a.ID, 1)
	if _, err := l.DB().Exec("DELETE FROM search_docs"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".away"); err != nil {
		t.Fatal(err)
	}
	if err := x.Update(ctx, a.ID); err == nil {
		t.Error("no error")
	}
	wantIDs(t, x, "golf", a.ID)
	if err := os.Rename(dir+".away", dir); err != nil {
		t.Fatal(err)
	}
	update(t, x, a.ID)
	wantIDs(t, x, "hotel", a.ID)
}

func TestCaps(t *testing.T) {
	l, x := setUp(t)
	// Six files of just over the cap for one: four of them fill the artifact's.
	content := map[string]string{}
	for i, name := range []string{"index.html", "b.md", "c.md", "d.md", "e.md", "f.md"} {
		content[name] = strings.Repeat("é ", maxFileBytes/3) + " past" + string(rune('a'+i))
	}
	a := add(t, l, x, library.New{}, content)
	var size int
	if err := l.DB().QueryRow("SELECT length(CAST(body AS BLOB)) FROM search_docs WHERE artifact_id = ?", a.ID).Scan(&size); err != nil {
		t.Fatal(err)
	}
	if size > maxArtifactBytes+16 || size < maxArtifactBytes/2 {
		t.Errorf("body of %d bytes", size)
	}
	wantIDs(t, x, "pasta")
}

// A folder is searched with those under it, and before the limit.
func TestFolder(t *testing.T) {
	l, x := setUp(t)
	top, err := l.CreateFolder(ctx, 0, "top")
	if err != nil {
		t.Fatal(err)
	}
	sub, err := l.CreateFolder(ctx, top.ID, "sub")
	if err != nil {
		t.Fatal(err)
	}
	page := map[string]string{"page.html": "<p>none</p>"}
	outside := add(t, l, x, library.New{Title: "Zebra"}, page)
	direct := add(t, l, x, library.New{Title: "two", Tags: []string{"zebra"}, FolderID: top.ID}, page)
	deep := add(t, l, x, library.New{Title: "three", FolderID: sub.ID}, map[string]string{"page.html": "<p>zebra</p>"})
	for folder, want := range map[int64][]string{
		0: {outside.ID, direct.ID, deep.ID}, top.ID: {direct.ID, deep.ID}, sub.ID: {deep.ID}, 99: {},
	} {
		if got, err := x.Search(ctx, "zebra", folder, 0); err != nil || !slices.Equal(got, want) {
			t.Errorf("folder %d: %v, %v, want %v", folder, got, err, want)
		}
	}
	// The one outside ranks first, and takes no place of the limit.
	if got, err := x.Search(ctx, "zebra", top.ID, 1); err != nil || !slices.Equal(got, []string{direct.ID}) {
		t.Errorf("limit in a folder: %v, %v", got, err)
	}
}

// A query with diacritics reads the text of every hit. It must not copy it, and
// every hit is still returned in its place.
func TestAccentedSearchMemory(t *testing.T) {
	l, x := setUp(t)
	text := strings.Repeat("ma ", maxFileBytes/4)
	var plain []string
	for range 4 {
		plain = append(plain, add(t, l, x, library.New{}, map[string]string{"a.md": text}).ID)
	}
	exact := add(t, l, x, library.New{}, map[string]string{"a.md": text + "má"})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got, err := x.Search(ctx, "má", 0, 0)
	runtime.ReadMemStats(&after)
	if err != nil || len(got) != 5 || got[0] != exact.ID {
		t.Fatalf("%v, %v", got, err)
	}
	for _, id := range plain {
		if !slices.Contains(got, id) {
			t.Errorf("%s is lost", id)
		}
	}
	per := (after.TotalAlloc - before.TotalAlloc) / 5
	if per > 4*uint64(len(text)) {
		t.Errorf("%d bytes allocated for each hit of %d bytes of text", per, len(text))
	}
}

// The words of a query with diacritics, as typed: whole but for the last, and a
// word of several tokens one after the other.
func TestExactMatch(t *testing.T) {
	for _, c := range []struct {
		query, text string
		want        bool
	}{
		{"má", "MÁ", true},
		{"má", "ma", false},
		{"má", "xmá", false},
		{"má", "(mát)", true},
		{"má x", "mát x", false},
		{"má x", "x, má", true},
		{"đường-dẫn", "Đường / dẫn.", true},
		{"đường-dẫn", "đường x dẫn", false},
		{"đường-dẫn", "đường", false},
		{"đường-dẫn x", "đường dẫnn x", false},
		{"dẫn đường", "đường dẫn", true},
	} {
		got := len(missing(needles(terms(c.query), unicode.ToLower), unicode.ToLower, c.text)) == 0
		if got != c.want {
			t.Errorf("%q in %q = %v", c.query, c.text, got)
		}
	}
}
