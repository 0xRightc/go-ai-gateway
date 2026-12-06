package mcp

import (
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/frontend"
	"net/http"
)

func ServerHandler(appCtx *appcontext.AppCtx) http.Handler {
	frontendHandler := frontend.Builders[appCtx.Settings.GlobalConfig.FrontEnd.Name]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headerMeta := frontendHandler(r.Header)

		msgSchema, err := ParseClientMessage(r.Body)
		if err != nil {
			(&ResponseError{
				StatusCode: http.StatusBadRequest,
				Message:    err.Error(),
				Code:       ParseError,
			}).write(w)
			return
		}

		switch msgSchema.Method {
		case Initialize:
			writeServerMessage(w, msgSchema.Id)
			return

		case Cancelled, Initialized:
			w.WriteHeader(http.StatusAccepted)
			return

		case Ping:
			writePingMessage(w, msgSchema.Id)
			return

		case ToolsList:
			writeListToolResult(w, appCtx.ToolCore, msgSchema.Id)
			return

		case ToolsCall:
			params, err := parserCallToolArgs(msgSchema.Params.ParamsExtra)
			if err != nil {
				(&ResponseError{
					StatusCode: http.StatusBadRequest,
					Message:    err.Error(),
					Code:       ParseError,
				}).write(w)
				return
			}

			writeCallTooResult(w, msgSchema.Id, headerMeta, r.Context(), params, appCtx.ToolCore)
			return
		}

	})
}
