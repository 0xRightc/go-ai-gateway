package apiclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go-ai-gateway/internal/apperror"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

type endpoint struct {
	BaseUrl   string
	ErrorCode []string
	Headers   http.Header
}

type APIClient struct {
	endpoints map[provider.Name]endpoint
	client    *http.Client
}

func NewAPIClient(settings *configstore.Settings) *APIClient {
	c := &APIClient{
		endpoints: make(map[provider.Name]endpoint),
	}
	c.initClient(settings)

	return c
}

func (c *APIClient) initClient(settings *configstore.Settings) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = time.Second * 20

	c.client = &http.Client{Transport: transport}

	for name, value := range settings.GlobalConfig.ProviderMap {
		headers := http.Header{
			"Content-Type":  {"application/json"},
			"Authorization": {"Bearer " + value.ApiKey},
		}
		switch name {
		case provider.Gemini:
			headers.Del("Authorization")
			headers.Set("x-goog-api-key", value.ApiKey)

		case provider.Claude:
			headers.Set("anthropic-version", "2026-10-21")
		}

		c.endpoints[name] = endpoint{
			BaseUrl:   value.BaseURL,
			ErrorCode: value.ErrorCode,
			Headers:   headers,
		}
	}

	searchConfig := settings.GlobalConfig.WebSearch
	if searchConfig.Name == "" {
		return
	}

	headers := http.Header{
		"Content-Type":  {"application/json"},
		"Authorization": {"Bearer " + searchConfig.ApiKey},
	}

	switch searchConfig.Name {
	case provider.Parallel:
		headers.Del("Authorization")
		headers.Set("x-api-key", searchConfig.ApiKey)
	}

	c.endpoints[searchConfig.Name] = endpoint{
		BaseUrl: searchConfig.BaseURL,
		Headers: headers,
	}

}

func (c *APIClient) getHeaders(name provider.Name) (http.Header, error) {
	config, ok := c.endpoints[name]
	if !ok {
		return nil, &apperror.GatewayError{
			Message:    fmt.Sprintf("%s API key is not configured", name),
			Code:       "provider_key_missing",
			HTTPStatus: http.StatusInternalServerError,
		}
	}

	return config.Headers.Clone(), nil
}

func (c *APIClient) buildRequest(reqDTO schemas.Request) (*http.Request, error) {
	config, ok := c.endpoints[reqDTO.Provider]
	if !ok {
		return nil, &apperror.GatewayError{
			Message:    fmt.Sprintf("provider %s not supported", reqDTO.Provider),
			Code:       "provider_not_supported",
			HTTPStatus: http.StatusBadRequest,
		}
	}

	fullUrl, err := url.JoinPath(config.BaseUrl, reqDTO.Path)
	if err != nil {
		return nil, &apperror.GatewayError{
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
		return nil, &apperror.GatewayError{
			Message:    err.Error(),
			Code:       "invalid_body",
			HTTPStatus: http.StatusBadRequest,
		}
	}

	header, err := c.getHeaders(reqDTO.Provider)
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
				return nil, &apperror.GatewayError{
					Message:    err.Error(),
					Code:       "GetBody_invalid",
					HTTPStatus: http.StatusInternalServerError,
				}
			}
		}

		// TODO: Caller must close resp.Body on success to release the connection; DoRun only closes it in handleUpstreamError.
		resp, err := c.client.Do(currentReq)
		if err != nil {
			if ctxErr := currentReq.Context().Err(); ctxErr != nil {
				if errors.Is(ctxErr, context.DeadlineExceeded) {
					return nil, &apperror.GatewayError{
						Message:    err.Error(),
						Code:       "DeadlineExceeded",
						HTTPStatus: http.StatusGatewayTimeout,
					}
				}

				return nil, ctxErr
			}

			if shouldRetryTransport(err) {
				slog.Warn("transport error, preparing to retry",
					"provider", reqDTO.Provider,
					"attempt", attempt,
					"error", err,
				)
				continue
			}
			return nil, &apperror.GatewayError{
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
				slog.Warn("retrying upstream request", "retry", attempt)
				continue
			}

			slog.Error("handleUpstreamError reached unexpected state: neither error nor retry")
			return nil, &apperror.GatewayError{
				Message:    "handleUpstreamError: unreachable state (retry=false, err=nil)",
				Code:       "gateway_internal_invariant",
				HTTPStatus: http.StatusBadGateway,
			}
		}

		return resp, nil

	}

	return nil, &apperror.GatewayError{
		Message:    fmt.Sprintf("max retry attempts reached, aborting request, provider: %s", reqDTO.Provider),
		Code:       "run_maxRetry_failed",
		HTTPStatus: http.StatusBadGateway,
	}
}
