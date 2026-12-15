package toolruntime

import (
	"iter"
	"log/slog"
	"maps"
)

/*
This file handles static collection and registration of local tools.

Each tool calls registerTool() from its own init() function during Go package
initialization, avoiding the need to maintain a centralized tool registry list.

Go guarantees package-level variables are initialized before init() runs, so
toolCollector is always ready before any tool registers itself.

This stage only collects tool prototypes; it does not depend on runtime
configuration, build tool schemas, or execute tool logic.

During runtime initialization, getToolPrototypes() returns all collected
prototypes for filtering, schema generation, and loading according to runtime
configuration.

To add a new tool, implement the LocalTool interface and call registerTool()
from that file's init() function.
*/

var toolCollector = make(map[string]LocalTool)

func registerTool(tool LocalTool) {
	name := tool.ToolName()
	if _, ok := toolCollector[name]; ok {
		slog.Error("tool duplicate registered", "tool_name", name)
		return
	}

	toolCollector[name] = tool

}

func getToolPrototypes() iter.Seq[LocalTool] {
	return maps.Values(toolCollector)
}
