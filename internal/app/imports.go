package app

// The import from ccviewer and ccweb (docs/artifacts/00-overview.md §8), which
// only the user starts. package migrate does the work; the pages hear of what it
// added through the change hook of the library, which also reads the origin key
// anew when the import took over that of another app.

import (
	"context"
	"sync"

	"devtools/artifacts/internal/migrate"
	"devtools/core/redact"
)

// Imports brings in the artifacts of the old apps.
type Imports struct {
	deps      *Holder
	getenv    func(string) string
	configDir func() (string, error)
	// mu lets one run at a time.
	mu sync.Mutex
}

// NewImports returns the service. It does no I/O. getenv and configDir
// (os.Getenv and os.UserConfigDir) say where the old apps keep their data.
func NewImports(deps *Holder, getenv func(string) string, configDir func() (string, error)) *Imports {
	return &Imports{deps: deps, getenv: getenv, configDir: configDir}
}

// ImportResult is what an import did. Error is why it stopped early, "" when it
// went through; the report then holds what was done until there.
type ImportResult struct {
	Report migrate.Report `json:"report"`
	Error  string         `json:"error"`
}

// Sources returns the data directories an import reads, none when the app runs
// with a data directory of its own and no source is named.
func (i *Imports) Sources(ctx context.Context) ([]migrate.Source, error) {
	if _, err := i.deps.Get(); err != nil {
		return nil, err
	}
	return migrate.DefaultSources(i.getenv, i.configDir)
}

// Run imports the artifacts of the sources and says what became of each. While
// the app of a source is running nothing is imported, and the error names the
// app to quit.
func (i *Imports) Run(ctx context.Context) (ImportResult, error) {
	var none ImportResult
	d, err := i.deps.Get()
	if err != nil {
		return none, err
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	sources, err := migrate.DefaultSources(i.getenv, i.configDir)
	if err != nil {
		return none, err
	}
	report, err := migrate.Run(ctx, d.Library, sources)
	result := ImportResult{Report: report}
	if err != nil {
		// With nothing done the error is all there is to say.
		if len(report.Sources) == 0 {
			return none, err
		}
		result.Error = redact.String(err.Error())
	}
	return result, nil
}
