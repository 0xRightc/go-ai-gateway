package appcontext

import (
	"fmt"
	"go-ai-gateway/internal/apiclient"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/database"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/models"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/toolscore"
	"strings"
)

type AppCtx struct {
	RootPath      string
	Settings      *configstore.Settings
	Client        *apiclient.APIClient
	HandlerModels *models.HandlerModels
	GateWayKey    string
	GormDB        *database.DBStore
	ToolCore      *toolscore.ToolsCore

	LogClose func()
}

func NewAppCtx() *AppCtx {
	ctx := &AppCtx{}

	rootPath, err := loadPath()
	if err != nil {
		panic(fmt.Errorf("appCtx rootPath Error：%w", err))
	}
	ctx.RootPath = rootPath

	logClose, err := infra.SetupLogger(rootPath)
	if err != nil {
		panic(err)
	}
	ctx.LogClose = logClose

	settings, err := configstore.NewSettings(rootPath)
	if err != nil {
		panic(fmt.Errorf("setting build Error: %w", err))
	}

	ctx.Settings = settings

	providerKey, err := buildProviderKey(ctx.RootPath)
	if err != nil {
		panic(fmt.Errorf(".env错误: %w", err))
	}

	key, ok := providerKey[provider.Gateway]
	if !ok {
		panic("致命错误, gateway KEY 为空")
	}
	ctx.GateWayKey = strings.TrimSpace(key)

	ctx.Client = apiclient.NewAPIClient(settings.ClientERRCode, providerKey)

	ctx.HandlerModels = models.NewHandlerModels(ctx.Client)

	gormDB, err := database.NewDBStore(ctx.RootPath)
	if err != nil {
		panic(err)
	}
	ctx.GormDB = gormDB

	toolCore, err := toolscore.NewToolsCore(ctx.GormDB)
	if err != nil {
		panic(fmt.Errorf("localTool core 引导失败 %w", err))
	}
	ctx.ToolCore = toolCore

	return ctx
}
