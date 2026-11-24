package apiclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go-ai-gateway/internal/exceptions"
	"go-ai-gateway/internal/provider"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"syscall"
	"time"
)

func shouldRetryTransport(err error) bool {
	if err == nil {
		return false
	}

	// 网络超时：连接、响应头等待等
	netErr, ok := errors.AsType[net.Error](err)
	if ok && netErr.Timeout() {
		return true
	}

	// 临时 DNS 错误
	if dnsErr, ok := errors.AsType[*net.DNSError](err); ok {
		return dnsErr.IsTemporary
	}

	// TCP 连接被拒绝
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}

	return false
}

type providerError struct {
	Error struct {
		Message string `json:"message"`
		Code    string `json:"code"`

		Type string `json:"type"`
	} `json:"error"`
}

func executeBackoff(
	ctx context.Context,
	base float64,
	jitterMax time.Duration,
	jitterMin time.Duration,
	attempt int) error {

	backoff := time.Duration(math.Pow(base, float64(attempt))) * time.Second
	jitter := jitterMin + rand.N(jitterMax-jitterMin)

	timer := time.NewTimer(backoff + jitter)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()

	case <-timer.C:
		return ctx.Err()
	}
}

func (c *APIClient) handleUpstreamError(
	name provider.Name,
	statusCode int,
	body io.ReadCloser,
	attempt int,
	ctx context.Context) (bool, error) {

	defer func() {
		_ = body.Close()
	}()

	var upstreamErr providerError

	raw, err := io.ReadAll(body)
	if err != nil {
		return false, err
	}

	fmt.Printf("UpstreamError Body: %q\n", raw)

	err = json.Unmarshal(raw, &upstreamErr)

	//err := json.NewDecoder(body).Decode(&upstreamErr)
	if err != nil {
		return false, &exceptions.GatewayError{
			Message:    "Failed to decode upstream error: " + err.Error(),
			Code:       "upstream_decode_failed",
			HTTPStatus: statusCode,
		}
	}

	code := upstreamErr.Error.Code
	if code == "" && name == provider.Claude {
		code = upstreamErr.Error.Type
	}

	retry := false
	var jitterMax, jitterMin time.Duration

	switch name {
	case provider.Openai, provider.Gemini, provider.Claude:
		providerRetryCode, ok := c.errorCode[name]
		if !ok {
			return false, &exceptions.GatewayError{
				Message:    fmt.Sprintf("%s | 读取重试Error_code白名单出现错误,检查配置文件", name),
				Code:       "gateway_config_failed",
				HTTPStatus: http.StatusInternalServerError,
			}
		}
		retryable := slices.Contains(providerRetryCode, code)

		switch {
		case (statusCode == 429 || statusCode == 503) && retryable:
			retry = true
			jitterMin = 900 * time.Millisecond
			jitterMax = 2 * time.Second

		case statusCode == 500:
			retry = true
			jitterMin = 100 * time.Millisecond
			jitterMax = 900 * time.Millisecond

		case retryable:
			retry = true
			jitterMin = 100 * time.Millisecond
			jitterMax = 900 * time.Millisecond
		}

	default:
		switch statusCode {
		case 429, 503:
			retry = true
			jitterMin = 900 * time.Millisecond
			jitterMax = 2 * time.Second

		case 500, 502, 504:
			retry = true
			jitterMin = 100 * time.Millisecond
			jitterMax = 900 * time.Millisecond
		}
	}

	if retry && attempt != maxAttempts {
		if err := executeBackoff(ctx, 2, jitterMax, jitterMin, attempt); err != nil {
			return false, err
		}
		return true, nil
	}

	return false, &exceptions.GatewayError{
		Message:    fmt.Sprintf("UpstreamError, provider: %s, baseErrMsg: %s", name, upstreamErr.Error.Message),
		Code:       "upstream_error",
		HTTPStatus: statusCode,
	}

}
