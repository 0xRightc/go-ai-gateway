package models

import (
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/apiclient"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"regexp"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

type CacheEntry struct {
	mu        sync.RWMutex
	models    ResponseModels
	expiresAt time.Time
}

type HandlerModels struct {
	client *apiclient.APIClient
	cache  map[provider.Name]*CacheEntry
	flight singleflight.Group
}

func NewHandlerModels(client *apiclient.APIClient) *HandlerModels {
	cm := &HandlerModels{
		cache:  make(map[provider.Name]*CacheEntry),
		client: client,
	}

	for _, name := range provider.AllLLM() {
		cm.cache[name] = &CacheEntry{}
	}

	return cm
}

func (cm *HandlerModels) getModels(name provider.Name) (ResponseModels, bool, error) {
	cache, ok := cm.cache[name]
	if !ok {
		return ResponseModels{}, false, fmt.Errorf("getModels: provider %s not found in cache", name)
	}

	cache.mu.RLock()
	defer cache.mu.RUnlock()

	if cache.expiresAt.IsZero() || !time.Now().Before(cache.expiresAt) {
		return ResponseModels{}, false, nil
	}

	models := cache.models
	models.Data = slices.Clone(cache.models.Data)
	return models, true, nil

}

func (cm *HandlerModels) setModels(name provider.Name, models ResponseModels) {
	cache := cm.cache[name]
	cache.mu.Lock()
	defer cache.mu.Unlock()

	models.Data = slices.Clone(models.Data)

	cache.models = models
	cache.expiresAt = time.Now().Add(time.Minute * 10)
}

func (cm *HandlerModels) fetchModels(schema schemas.Request) (ResponseModels, error) {
	resp, err := cm.client.DoRun(schema)

	if err != nil {
		return ResponseModels{}, err
	}

	defer func() { _ = resp.Body.Close() }()

	var data any
	if schema.Provider == provider.Gemini {
		data = &GeminiModels{}
	} else {
		data = &ResponseModels{}
	}

	if err := json.UnmarshalRead(resp.Body, data); err != nil {
		return ResponseModels{}, err
	}

	switch v := data.(type) {
	case *GeminiModels:
		return *(*ResponseModels)(v), nil

	case *ResponseModels:
		return *v, nil

	default:
		return ResponseModels{}, fmt.Errorf("unexpected type: %T", data)
	}

}

func (cm *HandlerModels) GetModels(schema schemas.Request, modelsRole []*regexp.Regexp) (ResponseModels, error) {
	data, ok, err := cm.getModels(schema.Provider)
	if err != nil {
		return ResponseModels{}, err
	}

	if ok {
		return data, nil
	}

	val, err, _ := cm.flight.Do(string(schema.Provider), func() (any, error) {
		data, ok, err := cm.getModels(schema.Provider)
		if err != nil {
			return nil, err
		}
		if ok {
			return data, nil
		}

		data, err = cm.fetchModels(schema)
		if err != nil {
			return nil, err
		}

		data.FilterModels(modelsRole)
		if len(data.Data) == 0 {
			return ResponseModels{}, fmt.Errorf("%s no models found", schema.Provider)
		}

		cm.setModels(schema.Provider, data)
		return data, nil

	})
	if err != nil {
		return ResponseModels{}, err
	}

	result, ok := val.(ResponseModels)
	if !ok {
		return ResponseModels{}, fmt.Errorf("unexpected type: %T", val)
	}
	result.Data = slices.Clone(result.Data)
	return result, nil
}
