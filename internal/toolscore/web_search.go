package toolscore

type WebSearch struct {
	Q         string `json:"q" desc:"搜索关键词,最多包含600个字母"`
	Freshness string `json:"freshness" desc:"搜索时效性"`
}
