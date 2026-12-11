package claudeConverter

type ClaudeStreamConverter struct{}

func NewStreamConverter() *ClaudeStreamConverter {
	return &ClaudeStreamConverter{}
}

func (c *ClaudeStreamConverter) ConvertRun(line []byte) ([]byte, bool, error) {

	return nil, false, nil
}
