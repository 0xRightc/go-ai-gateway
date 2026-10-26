package models

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"slices"
	"strings"
)

type Model struct {
	ID string `json:"id"`
}
type ResponseModels struct {
	Data []Model `json:"data"`
}

func (r *ResponseModels) FilterModels(filter []*regexp.Regexp) {
	r.Data = slices.DeleteFunc(r.Data, func(model Model) bool {
		return !slices.ContainsFunc(filter, func(re *regexp.Regexp) bool {
			return re.MatchString(model.ID)
		})
	})
}

type GeminiModels ResponseModels

func (g *GeminiModels) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var raw struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}

	if err := json.UnmarshalDecode(dec, &raw); err != nil {
		return err
	}

	g.Data = make([]Model, 0, len(raw.Models))
	for _, m := range raw.Models {
		g.Data = append(g.Data, Model{ID: strings.TrimPrefix(m.Name, "models/")})
	}

	return nil
}
