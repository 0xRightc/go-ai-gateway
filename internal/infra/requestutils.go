package infra

import (
	"slices"
)

func RemoteFilter(filter []string, tools []map[string]any) []map[string]any {
	return slices.DeleteFunc(tools, func(item map[string]any) bool {
		nameStr, ok := item["name"].(string)
		if !ok {
			return true
		}

		return !slices.Contains(filter, nameStr)
	})
}
