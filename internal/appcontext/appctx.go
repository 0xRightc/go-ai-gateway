package appcontext

import (
	"fmt"
	"go-ai-gateway/internal/apiclient"
	"go-ai-gateway/internal/database"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/models"
	"go-ai-gateway/internal/provider"
	"strings"
)

type AppCtx struct {
	RootPath      string
	Settings      *database.Settings
	Client        *apiclient.APIClient
	HandlerModels *models.HandlerModels
	GateWayKey    string

	LogClose func()
}

func NewAppCtx() *AppCtx {
	ctx := &AppCtx{}

	rootPath, err := loadPath()
	if err != nil {
		panic(fmt.Errorf("AppCtx rootPath Error：%w\n", err))
	}
	ctx.RootPath = rootPath

	logClose, err := infra.SetupLogger(rootPath)
	if err != nil {
		panic(err)
	}
	ctx.LogClose = logClose

	settings, err := database.NewSettings(rootPath)
	if err != nil {
		panic(fmt.Errorf("setting build Error: %w\n", err))
	}

	ctx.Settings = settings

	providerKey, err := buildProviderKey(ctx.RootPath)
	if err != nil {
		panic(fmt.Errorf(".env错误: %w\n", err))
	}
	ctx.GateWayKey = strings.TrimSpace(providerKey[provider.Gateway])

	ctx.Client = apiclient.NewAPIClient(settings.ClientERRCode, providerKey)

	ctx.HandlerModels = models.NewHandlerModels(ctx.Client)

	return ctx
}
