package apiclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go-ai-gateway/internal/exceptions"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

type APIClient struct {
	errorCode map[provider.Name][]string
	keyMap    map[provider.Name]string
	client    *http.Client
}

func NewAPIClient(errCode map[provider.Name][]string, keyMap map[provider.Name]string) *APIClient {
	c := &APIClient{
		errorCode: errCode,
		keyMap:    keyMap,
	}

	c.client = setClient()

	return c
}

func setClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = time.Second * 20

	return &http.Client{Transport: transport}
}

func (c *APIClient) buildHeaders(name provider.Name) (http.Header, error) {
	key, ok := c.keyMap[name]
	if !ok || key == "" {
		return nil, &exceptions.GatewayError{
			Message:    fmt.Sprintf("%s API Key 未配置", name),
			Code:       "provider_key_missing",
			HTTPStatus: http.StatusInternalServerError,
		}
	}

	headers := http.Header{
		"Content-Type":  {"application/json"},
		"Authorization": {"Bearer " + key},
	}

	switch name {
	case provider.Gemini:
		headers.Del("Authorization")
		headers.Set("x-goog-api-key", key)

	case provider.Claude:
		headers.Set("anthropic-version", "2023-06-01")
	}

	return headers, nil
}

func (c *APIClient) buildRequest(reqDTO schemas.Request) (*http.Request, error) {
	baseUrl, ok := provider.BaseURLs[reqDTO.Provider]
	if !ok {
		return nil, &exceptions.GatewayError{
			Message:    fmt.Sprintf("provider %s not supported", reqDTO.Provider),
			Code:       "provider_not_supported",
			HTTPStatus: http.StatusBadRequest,
		}
	}

	fullUrl, err := url.JoinPath(baseUrl, reqDTO.Path)
	if err != nil {
		return nil, &exceptions.GatewayError{
			Message:    err.Error(),
			Code:       "invalid_path",
			HTTPStatus: http.StatusBadRequest,
		}
	}

	req, err := http.NewRequestWithContext(
		reqDTO.ReqCtx,
		reqDTO.Method,
		fullUrl,
		bytes.NewReader(reqDTO.Body),
	)

	if err != nil {
		return nil, &exceptions.GatewayError{
			Message:    err.Error(),
			Code:       "invalid_body",
			HTTPStatus: http.StatusBadRequest,
		}
	}

	header, err := c.buildHeaders(reqDTO.Provider)
	if err != nil {
		return nil, err
	}

	req.Header = header

	return req, nil

}

const maxAttempts = 3

func (c *APIClient) DoRun(reqDTO schemas.Request) (*http.Response, error) {
	req, err := c.buildRequest(reqDTO)
	if err != nil {
		return nil, err
	}
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		currentReq := req
		if attempt > 1 {

			currentReq = req.Clone(req.Context())

			currentReq.Body, err = currentReq.GetBody()
			if err != nil {
				return nil, &exceptions.GatewayError{
					Message:    err.Error(),
					Code:       "GetBody_invalid",
					HTTPStatus: http.StatusInternalServerError,
				}
			}
		}

		// TODO: 成功返回的 resp.Body 必须由调用方 Close，接入 ChatFlow 后检查。 若此处TODO没删,那么就是没关
		resp, err := c.client.Do(currentReq)
		if err != nil {
			if ctxErr := currentReq.Context().Err(); ctxErr != nil {
				if errors.Is(ctxErr, context.DeadlineExceeded) {
					return nil, &exceptions.GatewayError{
						Message:    err.Error(),
						Code:       "DeadlineExceeded",
						HTTPStatus: http.StatusGatewayTimeout,
					}
				}

				return nil, ctxErr
			}

			if shouldRetryTransport(err) {
				slog.Warn("网络异常，准备重试",
					"provider", reqDTO.Provider,
					"attempt", attempt,
					"error", err,
				)
				continue
			}
			return nil, &exceptions.GatewayError{
				Message:    err.Error(),
				Code:       "do_request_failed",
				HTTPStatus: http.StatusInternalServerError,
			}
		}

		statusCode := resp.StatusCode
		if statusCode != http.StatusOK {
			isRetry, err := c.handleUpstreamError(reqDTO.Provider, statusCode, resp.Body, attempt, currentReq.Context())
			if err != nil {
				return nil, err
			}

			if isRetry {
				slog.Warn("client执行重试", "retry", attempt)
				continue
			}

			slog.Error("handleUpstreamError 穿透错误,未命中err and isRetry")
			return nil, &exceptions.GatewayError{
				Message:    "handleUpstreamError: unreachable state (retry=false, err=nil)",
				Code:       "gateway_internal_invariant",
				HTTPStatus: http.StatusBadGateway,
			}
		}

		return resp, nil

	}

	return nil, &exceptions.GatewayError{
		Message:    fmt.Sprintf("重试已达最大次数,放弃本次执行, provider: %s", reqDTO.Provider),
		Code:       "run_maxRetry_failed",
		HTTPStatus: http.StatusBadGateway,
	}
}
