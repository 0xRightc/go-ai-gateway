package compatbody

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"io"
	"slices"
	"strings"
)

type providerKey uint8

const ProviderNameKey providerKey = iota

type ReasoningConfig struct {
	Effort  provider.EffortGear           `json:"effort,omitzero"`
	Summary provider.SummaryGear          `json:"summary,omitzero"`
	Mode    provider.ReasoningModeGear    `json:"mode,omitzero"`
	Context provider.ReasoningContextGear `json:"context,omitzero"`
}

func ReasoningHook(pName provider.Name) json.Options {
	return json.WithUnmarshalers(
		json.UnmarshalFromFunc(
			func(decoder *jsontext.Decoder, target *ReasoningConfig) error {
				return json.UnmarshalDecode(
					decoder,
					target,
					provider.GearUnmarshalOptions(pName),
				)
			},
		),
	)
}

// ===== RequestDto ======

type CompatRequest interface {
	EncoderBody() ([]byte, error)
	GetBase() *CompatRequestDto
}

type StatefulCompatRequest interface {
	CompatRequest
	SetStateful(*string, []map[string]jsontext.Value)
}

type RequestConfigurer interface {
	Configure(frontend.HeadersMeta)
}

type CompatRequestFactory func(provider.Name, io.ReadCloser) (CompatRequest, error)

var CompatRequestMapping = map[provider.Name]CompatRequestFactory{
	provider.Xai:      NewCompatRequestFactory[XaiRequestDto],
	provider.Deepseek: NewCompatRequestFactory[DeepSeekRequestDto],
}

func NewCompatRequestFactory[T any, P interface {
	*T
	CompatRequest
}](pName provider.Name, body io.ReadCloser) (CompatRequest, error) {
	schema := P(new(T))
	if err := json.UnmarshalRead(
		body, schema,
		ReasoningHook(pName),
	); err != nil {
		return schema, err
	}

	base := schema.GetBase()

	base.ToolChoice = "auto"
	base.Instructions = schemas.SystemPrompt

	return schema, nil
}

type CompatRequestDto struct {
	// Grok rejects re-sending instructions on stateful requests with HTTP 400,
	// which differs fundamentally from OpenAI.
	Instructions string                      `json:"instructions,omitzero"`
	Stream       bool                        `json:"stream"`
	Model        string                      `json:"model"`
	Tools        []map[string]jsontext.Value `json:"tools"`
	Input        []map[string]jsontext.Value `json:"input"`

	ToolChoice string          `json:"tool_choice"`
	Reasoning  ReasoningConfig `json:"reasoning,omitzero"`

	// Left unset by default; omitted when nil to use the provider's default parallel tool call behavior.
	ParallelToolCalls *bool `json:"parallel_tool_calls,omitzero"`
}

func (c *CompatRequestDto) GetBase() *CompatRequestDto {
	return c
}

// ----- Xai -----

type XaiRequestDto struct {
	CompatRequestDto
	RespID *string `json:"previous_response_id,omitzero"`
	Store  bool    `json:"store"`

	// Sticky routing cache key; best-effort in practice depending on upstream factors, but kept enabled by default.
	PromptCacheKey string `json:"prompt_cache_key"`
}

func (x *XaiRequestDto) SetStateful(respId *string, newInput []map[string]jsontext.Value) {
	x.RespID = respId
	if respId != nil {
		x.Instructions = ""
	}

	x.Input = newInput
}

func (x *XaiRequestDto) Configure(meta frontend.HeadersMeta) {
	x.PromptCacheKey = meta.ChatID
	x.Store = true
}

func (x *XaiRequestDto) EncoderBody() ([]byte, error) {
	return infra.MarshalOrderlyBody(x)
}

func NewCompatRequestDto(pName provider.Name, body io.ReadCloser) (CompatRequest, error) {
	buildHandler, ok := CompatRequestMapping[pName]
	if !ok {
		return nil, fmt.Errorf("unknown compat request mapping %v", pName)
	}

	schemaInterFace, err := buildHandler(pName, body)
	if err != nil {
		return nil, fmt.Errorf("compat request mapping %v: %v", pName, err)
	}

	return schemaInterFace, nil
}

// ----- DeepSeek ------

type DeepSeekRequestDto struct {
	CompatRequestDto
}

type modelGear string

const (
	pro   modelGear = "pro"
	flash modelGear = "flash"
)

var deleteMapping = map[modelGear][]jsontext.Value{
	pro:   {jsontext.Value(`"deepseek_web_search"`), jsontext.Value(`"deepseek_read_url"`)},
	flash: {jsontext.Value(`"web_search"`)},
}

func deleteNativeTool(tools []map[string]jsontext.Value, model modelGear) []map[string]jsontext.Value {
	deleteTool := deleteMapping[model]
	return slices.DeleteFunc(tools, func(item map[string]jsontext.Value) bool {
		return slices.ContainsFunc(deleteTool, func(v jsontext.Value) bool {
			return bytes.Equal(v, item["type"])
		})
	})
}

func (d *DeepSeekRequestDto) EncoderBody() ([]byte, error) {
	model := strings.ToLower(d.Model)

	switch {
	case strings.HasPrefix(model, "deepseek-v4-pro"):
		d.Tools = deleteNativeTool(d.Tools, pro)

	case strings.HasPrefix(model, "deepseek-flash"):
		d.Tools = deleteNativeTool(d.Tools, flash)
	}

	return infra.MarshalOrderlyBody(d)
}
