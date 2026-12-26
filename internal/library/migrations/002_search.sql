-- The search tables (docs/artifacts/00-overview.md §7). internal/search fills
-- them; index_version is in app_settings.

-- What of an artifact is indexed, as it reads: snippets are cut from it.
CREATE TABLE search_docs (
    id          INTEGER PRIMARY KEY, -- the rowid of search_fts
    artifact_id TEXT    NOT NULL UNIQUE REFERENCES artifacts (id) ON DELETE CASCADE,
    version     INTEGER NOT NULL, -- whose files body and code are from, 0 if none
    title       TEXT    NOT NULL,
    meta        TEXT    NOT NULL,
    body        TEXT    NOT NULL,
    code        TEXT    NOT NULL
);

-- The same text folded in Go (diacritics, đ, case).
CREATE VIRTUAL TABLE search_fts USING fts5 (title, meta, body, code, tokenize = 'unicode61');

-- Also when the row goes with its artifact.
CREATE TRIGGER search_docs_drop_fts AFTER DELETE ON search_docs
BEGIN
    DELETE FROM search_fts WHERE rowid = OLD.id;
END;
