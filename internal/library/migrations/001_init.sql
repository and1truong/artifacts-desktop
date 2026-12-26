-- Schema v1 of the Artifacts library (docs/artifacts/00-overview.md §4). The
-- search tables are not here: they come with the search (002).
-- Times are in Unix milliseconds.

CREATE TABLE folders (
    -- Never given again, so that an old route cannot open another folder.
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    parent_id INTEGER REFERENCES folders (id), -- NULL at the top
    name      TEXT    NOT NULL,
    name_key  TEXT    NOT NULL
);

-- One name per parent. NULLs are distinct in a unique index, hence ifnull.
CREATE UNIQUE INDEX folders_name ON folders (ifnull(parent_id, 0), name_key);

CREATE TABLE artifacts (
    id              TEXT    NOT NULL PRIMARY KEY,
    title           TEXT    NOT NULL,
    description     TEXT    NOT NULL DEFAULT '',
    folder_id       INTEGER REFERENCES folders (id) ON DELETE SET NULL,
    current_version INTEGER NOT NULL,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    deleted_at      INTEGER NOT NULL DEFAULT 0, -- in Trash since, 0 if in use
    network         INTEGER NOT NULL DEFAULT 0,
    own_window      INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX artifacts_folder ON artifacts (folder_id);

CREATE TABLE versions (
    artifact_id     TEXT    NOT NULL REFERENCES artifacts (id) ON DELETE CASCADE,
    n               INTEGER NOT NULL,
    kind            TEXT    NOT NULL,
    entry           TEXT    NOT NULL,
    source          TEXT    NOT NULL DEFAULT '',
    origin_name     TEXT    NOT NULL DEFAULT '',
    size            INTEGER NOT NULL DEFAULT 0,
    files           INTEGER NOT NULL DEFAULT 0,
    md_preview_json TEXT,
    author          TEXT    NOT NULL,
    note            TEXT    NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    PRIMARY KEY (artifact_id, n)
);

CREATE TABLE artifact_tags (
    artifact_id TEXT NOT NULL REFERENCES artifacts (id) ON DELETE CASCADE,
    tag         TEXT NOT NULL,
    PRIMARY KEY (artifact_id, tag)
);

CREATE TABLE collections (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT    NOT NULL,
    name_key    TEXT    NOT NULL UNIQUE, -- the CLI names a collection
    description TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE collection_items (
    collection_id INTEGER NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    artifact_id   TEXT    NOT NULL REFERENCES artifacts (id) ON DELETE CASCADE,
    position      INTEGER NOT NULL,
    PRIMARY KEY (collection_id, artifact_id)
);

CREATE INDEX collection_items_artifact ON collection_items (artifact_id);

-- The ids of artifacts deleted for good are never given again: the host of an
-- artifact is made of its id, and the webview keeps what was stored under it.
CREATE TABLE deleted_artifact_ids (
    id TEXT NOT NULL PRIMARY KEY
);

-- Part of the statement that removes the record, so neither happens alone.
-- A migration that rebuilds artifacts must make the trigger again.
CREATE TRIGGER artifacts_keep_deleted_id AFTER DELETE ON artifacts
BEGIN
    INSERT OR IGNORE INTO deleted_artifact_ids (id) VALUES (OLD.id);
END;

CREATE TABLE app_settings (
    name  TEXT NOT NULL PRIMARY KEY,
    value BLOB NOT NULL
);

-- The CLI requests applied, so that none is applied twice.
CREATE TABLE requests (
    id     TEXT NOT NULL PRIMARY KEY,
    result TEXT NOT NULL
);

-- What was imported from ccviewer and ccweb. No reference to artifacts: one
-- deleted here is not imported again.
CREATE TABLE imports (
    source      TEXT NOT NULL,
    source_id   TEXT NOT NULL,
    artifact_id TEXT NOT NULL,
    PRIMARY KEY (source, source_id)
);
