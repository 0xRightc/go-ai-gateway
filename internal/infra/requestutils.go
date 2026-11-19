package infra

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
)

func RemoteFilter(filter []string, tools []map[string]jsontext.Value) []map[string]jsontext.Value {
	return slices.DeleteFunc(tools, func(item map[string]jsontext.Value) bool {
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
