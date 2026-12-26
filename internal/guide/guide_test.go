package guide

import (
	"encoding/json"
	"strings"
	"testing"
)

// The kinds, nav.json and the no-network default must be in the text
// (docs/artifacts/00-overview.md §9).
func TestText(t *testing.T) {
	for _, want := range []string{"index.html", "index.md", "index.tsx", "index.jsx", "nav.json", "has no network"} {
		if !strings.Contains(Text, want) {
			t.Errorf("the guide does not say %q", want)
		}
	}
}

// An agent copies the example, so it must be valid.
func TestNavExample(t *testing.T) {
	_, rest, found := strings.Cut(Text, "```json\n")
	example, _, closed := strings.Cut(rest, "```")
	if !found || !closed || !json.Valid([]byte(example)) {
		t.Fatalf("no valid JSON example: %q", example)
	}
}
