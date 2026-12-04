package provider

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
)

type EffortGear string

func (e *EffortGear) GetGear(pName Name) (EffortGear, error) {
	return getGear(*e, pName, effortMapping)
}

func (e *EffortGear) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return unmarshalGear(dec, e, effortMapping)
}

type SummaryGear string

func (s *SummaryGear) GetGear(pName Name) (SummaryGear, error) {
	return getGear(*s, pName, summaryMapping)
}

func (s *SummaryGear) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return unmarshalGear(dec, s, summaryMapping)
}

type ReasoningModeGear string

func (r *ReasoningModeGear) GetGear(pName Name) (ReasoningModeGear, error) {
	return getGear(*r, pName, reasonModeMapping)
}

func (r *ReasoningModeGear) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return unmarshalGear(dec, r, reasonModeMapping)
}

type ReasoningContextGear string

func (r *ReasoningContextGear) GetGear(pName Name) (ReasoningContextGear, error) {
	return getGear(*r, pName, reasonContextMapping)
}

func (r *ReasoningContextGear) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return unmarshalGear(dec, r, reasonContextMapping)
}

func getGear[T ~string](gear T, pName Name, mapping map[T]map[Name]T) (T, error) {
	if gear == "" {
		return "", nil
	}

	target, ok := mapping[gear][pName]
	if !ok {
		return "", fmt.Errorf("%q is not a valid gear name, provider: %q", gear, pName)
	}

	return target, nil
}

func unmarshalGear[T ~string](
	dec *jsontext.Decoder,
	target *T,
	allowMap map[T]map[Name]T) error {
	var zero T

	var gearString string
	if err := json.UnmarshalDecode(dec, &gearString); err != nil {
		return fmt.Errorf("failed to unmarshal %T: %w", zero, err)
	}

	gear := T(strings.TrimSpace(strings.ToLower(gearString)))
	// Gateway 策略：将空字符串和 none 归一化为零值，
	// 配合 omitzero 省略字段，由上游模型决定默认配置。
	if gear == "" || gear == "none" {
		*target = ""
		return nil
	}

	if _, ok := allowMap[gear]; !ok {
		return fmt.Errorf("unsupported %T value: %q", gear, gear)
	}

	*target = gear

	return nil

}

func newGearUnmarshaler[T ~string](pName Name, gearMapping map[T]map[Name]T) *json.Unmarshalers {
	return json.UnmarshalFromFunc(
		func(dec *jsontext.Decoder, target *T) error {
			err := unmarshalGear(dec, target, gearMapping)
			if err != nil {
				return err
			}

			newGear, err := getGear(*target, pName, gearMapping)
			if err != nil {
				return err
			}

			*target = newGear

			return nil
		},
	)
}

func GearUnmarshalOptions(pName Name) json.Options {
	return json.WithUnmarshalers(
		json.JoinUnmarshalers(
			newGearUnmarshaler(pName, effortMapping),
			newGearUnmarshaler(pName, summaryMapping),
			newGearUnmarshaler(pName, reasonModeMapping),
			newGearUnmarshaler(pName, reasonContextMapping),
		),
	)
}

const (
	Medium EffortGear = "medium"
	High   EffortGear = "high"
	Xhigh  EffortGear = "xhigh"
	Max    EffortGear = "max"

	AutoSummary SummaryGear = "auto"
	Concise     SummaryGear = "concise"
	Detailed    SummaryGear = "detailed"

	Standard ReasoningModeGear = "standard"
	Pro      ReasoningModeGear = "pro"

	AutoContext ReasoningContextGear = "auto"
	CurrentTurn ReasoningContextGear = "current_turn"
	AllTurns    ReasoningContextGear = "all_turns"
)

var effortMapping = map[EffortGear]map[Name]EffortGear{
	Medium: {
		Openai: Medium,
		Gemini: Medium,
		Claude: Medium,
	},
	High: {
		Openai: High,
		Gemini: High,
		Claude: High,
	},
	Xhigh: {
		Openai: Xhigh,
		Gemini: Xhigh,
		Claude: Xhigh,
	},
	Max: {
		Openai: Max,
		Gemini: Xhigh,
		Claude: Max,
	},
}

var summaryMapping = map[SummaryGear]map[Name]SummaryGear{
	AutoSummary: {
		Openai: AutoSummary,
		Gemini: AutoSummary,
		Claude: AutoSummary,
	},
	Concise: {
		Openai: Concise,
		Gemini: AutoSummary,
		Claude: AutoSummary,
	},
	Detailed: {
		Openai: Detailed,
		Gemini: AutoSummary,
		Claude: AutoSummary,
	},
}

var reasonModeMapping = map[ReasoningModeGear]map[Name]ReasoningModeGear{
	Standard: {
		Openai: Standard,
	},
	Pro: {
		Openai: Pro,
	},
}

var reasonContextMapping = map[ReasoningContextGear]map[Name]ReasoningContextGear{
	AutoContext: {
		Openai: AutoContext,
	},
	CurrentTurn: {
		Openai: CurrentTurn,
	},
	AllTurns: {
		Openai: AllTurns,
	},
}
