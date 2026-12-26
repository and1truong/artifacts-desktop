// Package guide holds the rules for writing an artifact: `artifacts guide`
// prints them, and the in-app agent's prompt is made from the same text.
package guide

import _ "embed"

// Text is the authoring rules. It names no CLI command, so that it also fits
// the prompt of an agent that has none.
//
//go:embed guide.txt
var Text string
