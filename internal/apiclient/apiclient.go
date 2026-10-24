package apiclient

import (
	"go-ai-gateway/internal/provider"
	"net/http"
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


func (c *APIClient) DoRun() ClientResult {

	return nil
}

