package infra

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
)

func RemoteFilter[M ~map[string]jsontext.Value, S []M](filter []string, tools S) S {
	return slices.DeleteFunc(tools, func(item M) bool {
		nameValue, ok := item["name"]
		if !ok {
			return true
		}
		var name string
		if err := json.Unmarshal(nameValue, &name); err != nil {
			return true
		}

		return !slices.Contains(filter, name)
	})
}
