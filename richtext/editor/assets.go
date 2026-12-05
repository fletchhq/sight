package editor

import _ "embed"

// The bundle is built by _build (maintainers only) and committed; see
// dist/MANIFEST.json for its sources and sizes.
var (
	//go:embed dist/sight-richtext.min.js
	scriptJS []byte
	//go:embed dist/sight-richtext.min.css
	styleCSS []byte
	//go:embed dist/icons.svg
	iconSymbols []byte
)
