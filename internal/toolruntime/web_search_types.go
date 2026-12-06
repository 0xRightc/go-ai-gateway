package toolruntime

import (
	"encoding/json/jsontext"
)

type AdvancedConfig struct {
	MaxResults   *int64 `json:"max_results,omitzero"`
	SourcePolicy struct {
		AfterDate *string `json:"after_date,omitzero"`
	} `json:"source_policy,omitzero"`
}

type ParallelConfig struct {
	SearchQueries    []string       `json:"search_queries"`
	Objective        string         `json:"objective"`
	MaxCharsTotal    *int64         `json:"max_chars_total,omitzero"`
	ClientModel      *string        `json:"client_model,omitzero"`
	AdvancedSettings AdvancedConfig `json:"advanced_settings,omitzero"`
	Mode             *string        `json:"mode,omitzero"`
}

type ParallelResponse struct {
	Results  jsontext.Value `json:"results"`
	Warnings jsontext.Value `json:"warnings"`
}
