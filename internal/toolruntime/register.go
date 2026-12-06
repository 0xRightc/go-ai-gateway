package toolruntime

import (
	"iter"
	"log/slog"
	"maps"
)

/*
本文件负责工具的静态收集与注册。

各工具通过自身文件中的 init() 调用 registerTool()，
在 Go 包初始化阶段自动完成工具原型注册，无需维护集中式工具清单。

Go 保证当前包的所有包级变量初始化先于 init() 执行，
因此 toolCollector 在各工具注册前必然已完成初始化。

本阶段仅收集工具原型，不依赖任何运行时配置，
不构建工具 Schema，也不执行具体工具业务。

Runtime 初始化时通过 getToolPrototypes() 获取全部工具原型，
并根据运行时配置完成筛选、Schema 构建及工具装载。

新增工具时，必须实现 LocalTool 接口，
并在对应文件的 init() 中主动调用 registerTool()。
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
