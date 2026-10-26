package provider

type Name string

const (
	Gateway  Name = "gateway"
	Openai   Name = "openai"
	Claude   Name = "claude"
	Gemini   Name = "gemini"
	Deepseek Name = "deepseek"
	Xai      Name = "xai"
)

func All() []Name {
	return []Name{
		Openai,
		Claude,
		Gemini,
		Deepseek,
		Xai,
	}
}

var BaseURLs = map[Name]string{
	Openai:   "https://api.openai.com",
	Gemini:   "https://generativelanguage.googleapis.com",
	Claude:   "https://api.anthropic.com",
	Xai:      "https://api.x.ai",
	Deepseek: "https://api.deepseek.com",
}
