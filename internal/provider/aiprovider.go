package provider

import (
	"maps"
	"slices"
)

type Name string

const (
	Gateway  Name = "gateway"
	Openai   Name = "openai"
	Claude   Name = "claude"
	Gemini   Name = "gemini"
	Deepseek Name = "deepseek"
	Xai      Name = "xai"
)

var providerLimit = map[Name]struct{}{
	Openai:   {},
	Claude:   {},
	Gemini:   {},
	Xai:      {},
	Deepseek: {},
}

func All() []Name {
	return slices.Collect(maps.Keys(providerLimit))
}

var BaseURLs = map[Name]string{
	Openai:   "https://api.openai.com",
	Gemini:   "https://generativelanguage.googleapis.com",
	Claude:   "https://api.anthropic.com",
	Xai:      "https://api.x.ai",
	Deepseek: "https://api.deepseek.com",
}
