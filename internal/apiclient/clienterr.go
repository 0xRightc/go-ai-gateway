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
		Detail  string `json:"detail"`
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

	decoderErr := json.NewDecoder(body).Decode(&upstreamErr)

	code := upstreamErr.Error.Code
	message := upstreamErr.Error.Message
	switch name {
	case provider.Claude:
		if code == "" {
			code = upstreamErr.Error.Type
		}

	case provider.Brave:
		message = upstreamErr.Error.Detail
	}

	retry := false
	var jitterMax, jitterMin time.Duration

	providerRetryCode := c.endpoints[name].ErrorCode

	switch {
	case decoderErr == nil && len(providerRetryCode) > 0:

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
	if code == "" {
		code = "upstream_error"
	}
	if message == "" {
		message = "unknown error"
	}

	return false, &exceptions.GatewayError{
		Message:    fmt.Sprintf("UpstreamError, provider: %s, baseErrMsg: %s", name, message),
		Code:       code,
		HTTPStatus: statusCode,
	}

}
