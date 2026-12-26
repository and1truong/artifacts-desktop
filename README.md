<p align="center">
  <img src="icon.png" alt="Artifacts icon" width="96" height="96" />
</p>

<h1 align="center">Artifacts</h1>

<p align="center">
  A local-first desktop library for interactive HTML, Markdown, and TSX artifacts.
</p>

Artifacts is a native desktop application for collecting, previewing, organizing, and revising self-contained web artifacts. It combines a Go/MyGo desktop shell, a React and TypeScript frontend, a SQLite-backed library, and a command-line interface that lets scripts and agents publish new artifact versions into the app.

<p align="center">
  <a href="#highlights">Highlights</a> •
  <a href="#artifact-formats">Formats</a> •
  <a href="#security-and-privacy-model">Security</a> •
  <a href="#command-line-interface">CLI</a> •
  <a href="#architecture">Architecture</a> •
  <a href="#development">Development</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/artifacts-library-dark.webp" />
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/artifacts-library-light.webp" />
    <img src="docs/assets/artifacts-library-light.webp" alt="Artifacts library interface" width="1440" />
  </picture>
</p>

<p align="center">
  <em>Interface preview rendered from the app's React UI with sample data. The image follows the reader's light or dark theme.</em>
</p>

> **Project status:** early development (`0.1.0`). The application is already structured around a security-conscious artifact viewer, but the repository is not yet a standalone buildable workspace; see [Development](#development).

## Highlights

- **Local-first library** — artifacts, metadata, versions, folders, collections, settings, and search indexes live in a private per-user data directory.
- **Multiple artifact formats** — HTML documents, Markdown documents, and React TSX/JSX components, either as one file or as a folder/zip with supporting assets.
- **Versioned by design** — every revision is preserved, can be previewed in history, and can be restored as a new version.
- **Organization tools** — nested folders, tags, ordered collections, descriptions, trash, and recovery.
- **Full-text search** — indexed search with ranked results and text snippets, including diacritic-aware matching.
- **Network off by default** — each artifact starts isolated; network access can be enabled explicitly for that artifact.
- **Isolated previews** — artifacts are served from separate generated origins rather than trusted application pages.
- **Optional dedicated windows** — an artifact can be configured to open in its own window with storage that persists across restarts and revisions.
- **Agent-assisted authoring** — the app can ask Claude to create or revise artifacts, with cancellation and atomic publication.
- **Scriptable CLI** — `artifacts add`, `revise`, `list`, `get`, and `guide` provide agent-friendly automation without bypassing the app's validation pipeline.
- **Legacy migration** — artifacts from the predecessor `ccviewer` and `ccweb` apps can be imported explicitly.

## Artifact formats

An artifact is a small, self-contained page or document. It may be:

| Kind | Entry point | Notes |
| --- | --- | --- |
| HTML | `index.html` | May include relative local assets. |
| Markdown | `index.md` | Rendered as Markdown; raw HTML is not rendered and remote images are not loaded. |
| TSX/JSX | `index.tsx` or `index.jsx` | Compiled in the viewer; React, Recharts, Lucide, and Tailwind 4 support are bundled. |

An artifact can be supplied as:

- a single `.html`, `.htm`, `.md`, `.tsx`, or `.jsx` file;
- a folder whose root contains the entry file; or
- a `.zip` archive with the same layout.

When several entry files are present, precedence is `index.html`, then `index.md`, then `index.tsx`, then `index.jsx`. A revision replaces the whole artifact, so every revision must contain all required files—not only the files that changed.

The built-in authoring rules are available at runtime with:

```sh
artifacts guide
```

## Security and privacy model

Artifacts treats saved web content as untrusted. Important protections include:

- artifact content is served through a dedicated `artifact:` scheme on per-artifact origins;
- the application frontend has a restrictive Content Security Policy;
- new artifacts have network access disabled unless the user enables it per artifact;
- external links require confirmation before opening in the system browser;
- forms cannot be submitted from artifact content;
- hidden files, symbolic links, `node_modules`, and credential-looking files are excluded from imports;
- Markdown is sanitized and remote images are not loaded;
- application logs are redacted before being written;
- the data directory is locked while in use so two app instances cannot write to the same library concurrently;
- historical versions open with networking disabled.

This is defense in depth, not a guarantee that arbitrary hostile content is safe. Treat artifacts from untrusted sources with appropriate care.

## Command-line interface

The `artifacts` CLI is designed for both people and coding agents. Mutating commands enter the app's inbox for validation and application; read-only commands inspect the library directly.

```text
Usage:
  artifacts add <path> [--title T] [--description D] [--tag t]... [--folder a/b] [--collection C] [--note N]
  artifacts revise <id> <path> [--base n] [--note N]
  artifacts list [query] [--json]
  artifacts get <id> --out <dir>
  artifacts guide    print the rules for writing an artifact
  artifacts help     print this text

Common options: --wait 30s, --no-launch
Exit status: 0 applied, 3 queued, 1 refused
```

Examples:

```sh
# Add a folder as a new artifact.
artifacts add ./dashboard --title "Operations Dashboard" --tag ops --tag internal

# Publish a replacement version.
artifacts revise <artifact-id> ./dashboard --note "Update the incident summary"

# Search titles, descriptions, tags, and IDs.
artifacts list incident

# Export the current version into a new or empty directory.
artifacts get <artifact-id> --out ./dashboard-copy
```

If the app is not running, `add` and `revise` can queue work and, on supported platforms, try to launch the app. A queued request is applied the next time Artifacts runs.

## Data directory and configuration

By default, Artifacts stores its data in the operating system's per-user configuration directory under `Artifacts`:

- **macOS:** `~/Library/Application Support/Artifacts`
- **Linux:** `~/.config/Artifacts` (or `$XDG_CONFIG_HOME/Artifacts`)
- **Windows:** `%AppData%\Artifacts`

Set `ART_DATA_DIR` to an absolute path to use a separate library, which is especially useful for tests and sandboxed runs:

```sh
export ART_DATA_DIR=/absolute/path/to/artifacts-data
```

The data directory contains the SQLite library, artifact files, logs, inbox state, and optional `config.yaml`. Supported configuration keys include:

```yaml
# Optional explicit path to the Claude executable.
claude_path: /absolute/path/to/claude

# Optional model override for the in-app agent.
agent_model: model-name
```

Unknown keys and invalid paths are rejected at startup rather than ignored silently.

## Architecture

```text
artifacts-desktop/
├── main.go                  Application registration and lifecycle
├── startup.go               Startup sequence, locking, library opening, services
├── cmd/artifacts/           CLI for adding, revising, listing, and exporting artifacts
├── frontend/                React/TypeScript application frontend
├── internal/
│   ├── agent/               Claude process integration and configuration
│   ├── app/                 Services exposed to the frontend, windows, policies
│   ├── datadir/             Data-directory resolution and ART_DATA_DIR handling
│   ├── guide/               Embedded artifact-authoring guide
│   ├── inbox/               CLI request queue and result protocol
│   ├── library/             SQLite library, versions, folders, collections, Trash
│   ├── migrate/             Import from predecessor applications
│   ├── nav/                 Optional artifact navigation trees
│   └── search/              Full-text indexing, snippets, and query handling
├── e2e/                     Native end-to-end and security-regression tests
└── testdata/                Test fixtures, including hostile-content probes
```

Key architectural choices:

- **Two-phase startup:** registration happens without I/O so generated bindings can be built; filesystem and window work starts only after the application is ready.
- **Single writer:** the app holds a file lock on the data directory and owns all writes to the library.
- **Inbox handoff:** the CLI writes add/revise requests into the data-directory inbox and waits for the app to validate and apply them.
- **Explicit trust boundary:** frontend services expose metadata and controlled operations; artifact files are served separately through the artifact scheme.
- **Testable host interfaces:** startup, window, filesystem, dialog, and CLI behavior are abstracted so tests can run without depending on a live desktop session.

## Development

### Prerequisites

- A Go toolchain compatible with the version in `go.mod`
- Bun for frontend bundling and TypeScript tests
- MyGo (`github.com/egoist/mygo`) for desktop bindings and application packaging
- Platform-specific webview/build requirements imposed by MyGo

### Workspace layout and current limitation

This repository currently contains source extracted from a larger `devtools` workspace. It is **not yet self-contained**:

- `go.mod` replaces `devtools/core` with `../core`;
- frontend source imports shared modules from sibling `ccviewer` and `tools` directories;
- `mygo.json` delegates the frontend build to `make -C .. art-web`.

A complete build therefore expects a workspace shaped approximately like:

```text
devtools/
├── Makefile
├── artifacts/   # this repository
├── core/
├── ccviewer/
└── tools/
```

Until those shared components are published or vendored, a fresh clone of `artifacts-desktop` by itself cannot be built end to end. This limitation is documented here intentionally so contributors do not mistake it for a local setup error.

### Common checks

Inside a complete workspace:

```sh
# Go unit and integration tests
go test ./...

# TypeScript library tests
bun test frontend/src
```

The `e2e/` suite exercises the native application shell, artifact isolation, preview behavior, and security boundaries. Those tests may require a graphical environment and platform-specific webview support.

## Contributing

The project favors small, verifiable changes:

1. Keep security boundaries explicit; do not route artifact content through trusted application pages.
2. Preserve atomicity: failed or cancelled imports and agent runs must not publish partial artifacts.
3. Add regression tests for bug fixes, especially around startup, locking, navigation, artifact isolation, and CLI/inbox behavior.
4. Keep user data private and redact sensitive values in errors and logs.
5. Document behavioral changes that affect artifact authors in `internal/guide/guide.txt` as well as user-facing surfaces.

## License

No license file has been added yet. Until one is provided, the source is publicly visible but not explicitly licensed for reuse.
