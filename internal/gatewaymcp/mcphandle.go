package gatewaymcp

import (
	"encoding/json/jsontext"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/frontend"
	"net/http"
)

func MCPHandler(appCtx *appcontext.AppCtx) http.Handler {
	headerHandler := frontend.Builders[appCtx.Settings.GlobalConfig.FrontEnd.Name]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routeSchema, err := parseJSON[ClientMessage](r.Body)
		if err != nil {
			McpErrorResponse{
				HttpStatusCode: http.StatusBadRequest,
				Code:           ParseError,
				Message:        err.Error(),
			}.WriteError(w)
			return
		}

		headerMeta := headerHandler(r.Header)

		switch routeSchema.Method {
		case Initialize:
			WriteServerMessage(jsontext.Value(routeSchema.Id), w)
			return

		case Initialized:
			w.WriteHeader(http.StatusAccepted)
			return

		case Ping:
			WritePing(jsontext.Value(routeSchema.Id), w)
			return

		case ToolsList:
			WriteToolsList(jsontext.Value(routeSchema.Id), w, appCtx)
			return

		case ToolsCall:
			params, err := parseJSON[ToolParams](routeSchema.Params.Extra)
			if err != nil {
				McpErrorResponse{
					HttpStatusCode: http.StatusBadRequest,
					Code:           InvalidParams,
					Message:        err.Error(),
				}.WriteError(w)
				return
			}

			ToolsExecute(appCtx,
				r.Context(),
				headerMeta, params,
				jsontext.Value(routeSchema.Id),
				w,
			)
			return

		case Cancelled:
			w.WriteHeader(http.StatusAccepted)
			return

		}

	})
}
