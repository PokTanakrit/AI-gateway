package assets

import "embed"

// Files contains the editable source fixtures and knowledge shipped with the gateway.
//
//go:embed mock_data/*.json knowledge
var Files embed.FS
