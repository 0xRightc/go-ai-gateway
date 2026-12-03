package sse

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"strings"
)

type EventMetaData struct {
	Route string `json:"type"`
	Raw   []byte `json:"-"`
	Data  []byte `json:"-"`
}

func DeconstructEvent(event []byte) (EventMetaData, error) {
	hasEvent := false
	var eventMetaData EventMetaData
	eventMetaData.Raw = event

	for line := range bytes.SplitSeq(event, []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))

		switch {
		case len(line) == 0:
			continue

		case bytes.HasPrefix(line, []byte(":")):
			continue

		case bytes.HasPrefix(line, []byte("event:")):
			if hasEvent == true {
				return eventMetaData, fmt.Errorf("DeconstructEvent invalid event, Multiple event lines,"+
					"event_one: %q, event_two: %q", eventMetaData.Raw, line)
			}
			hasEvent = true

			continue

		case bytes.HasPrefix(line, []byte("data:")):
			data, _ := bytes.CutPrefix(line, []byte("data:"))
			data, _ = bytes.CutPrefix(data, []byte(" "))

			eventMetaData.Data = append(eventMetaData.Data, data...)
			eventMetaData.Data = append(eventMetaData.Data, []byte("\n")...)

		default:
			return eventMetaData, fmt.Errorf("unknown Event %q", line)
		}

	}

	if eventMetaData.Data != nil {
		eventMetaData.Data = bytes.TrimSuffix(eventMetaData.Data, []byte("\n"))

		if err := json.Unmarshal(eventMetaData.Data, &eventMetaData); err != nil {
			return eventMetaData, fmt.Errorf("DeconstructEvent unmarshal err: %w, raw=%q, data=%q",
				err, eventMetaData.Raw, eventMetaData.Data)
		}
	}

	route := strings.TrimSpace(eventMetaData.Route)
	if route == "" {
		return eventMetaData, fmt.Errorf("DeconstructEvent empty route, rawData: %q", eventMetaData.Raw)
	}

	eventMetaData.Route = route

	return eventMetaData, nil

}
