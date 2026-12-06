package appcontext

import (
	"fmt"
	"go-ai-gateway/internal/apiclient"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/database"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/models"
	"go-ai-gateway/internal/toolruntime"
	"log/slog"
	"slices"
)

type AppCtx struct {
	RootPath      string
	Settings      *configstore.Settings
	Client        *apiclient.APIClient
	HandlerModels *models.HandlerModels
	GateWayKey    string
	GormDB        *database.DBStore
	ToolCore      *toolruntime.ToolsCore

	safeClose []func() error
}

func (ctx *AppCtx) SafeCloser() {
	slog.Info("releasing application resources")
	for _, fn := range slices.Backward(ctx.safeClose) {
		if err := fn(); err != nil {
			slog.Error("resource cleanup failed", "err", err)
			continue
		}
	}
}

func NewAppCtx() (_ *AppCtx, err error) {
	ctx := &AppCtx{}
	defer func() {
		if err != nil {
			ctx.SafeCloser()
		}
	}()

	rootPath, err := loadPath()
	if err != nil {
		return nil, fmt.Errorf("appCtx rootPath Error：%w", err)
	}
	ctx.RootPath = rootPath

	logClose, err := infra.SetupLogger(rootPath)
	if err != nil {
		return nil, fmt.Errorf("appCtx SetupLogger err: %w", err)
	}
	ctx.safeClose = append(ctx.safeClose, logClose)

	rawKeyMap, err := LoadEnv(ctx.RootPath)
	if err != nil {
		return nil, fmt.Errorf("appCtx LoadEnv err: %w", err)
	}

	settings, err := configstore.NewSettings(rootPath, rawKeyMap)
	if err != nil {
		return nil, fmt.Errorf("appCtx NewSettings err: %w", err)
	}

	ctx.GateWayKey = settings.GlobalConfig.Server.GatewayKey
	ctx.Settings = settings

	ctx.Client = apiclient.NewAPIClient(settings)

	ctx.HandlerModels = models.NewHandlerModels(ctx.Client)

	gormDB, err := database.NewDBStore(ctx.RootPath)
	if err != nil {
		return nil, fmt.Errorf("appCtx NewDBStore err: %w", err)
	}

	ctx.safeClose = append(ctx.safeClose, gormDB.CloseDB)
	ctx.GormDB = gormDB

	toolCore, err := toolruntime.NewToolsCore(ctx.GormDB, settings.GlobalConfig, ctx.Client)
	if err != nil {
		return nil, fmt.Errorf("appCtx NewToolsCore err: %w", err)
	}

	ctx.ToolCore = toolCore

	return ctx, nil
}
