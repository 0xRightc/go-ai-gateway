package configstore

import _ "embed"

//go:embed templates/settings.yaml
var settingsTemplate []byte
