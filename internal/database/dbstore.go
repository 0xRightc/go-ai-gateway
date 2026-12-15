package database

import (
	"context"
	"fmt"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/database/dbtables"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/provider"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type DBStore struct {
	GormDB   *gorm.DB
	rootPath string
}

func NewDBStore(rootPath string) (*DBStore, error) {
	db := &DBStore{
		rootPath: rootPath,
	}

	initDB, err := db.openDB()
	if err != nil {
		return nil, err
	}
	db.GormDB = initDB

	return db, nil
}

func (d *DBStore) openDB() (*gorm.DB, error) {
	dbPath := filepath.Join(d.rootPath, "data", "gateway.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %w", err)
	}

	params := url.Values{
		"_foreign_keys": {"on"},
		"_journal_mode": {"wal"},
		"_synchronous":  {"NORMAL"},
		"_busy_timeout": {"5000"},
	}.Encode()

	path := filepath.ToSlash(dbPath)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}

	dsn := (&url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: params,
	}).String()

	gormDB, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		return nil, err
	}

	sqlDB, err := gormDB.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(5)
	sqlDB.SetMaxIdleConns(3)

	if err := gormDB.AutoMigrate(
		&dbtables.UserUsage{},
		&dbtables.ChatRecord{},
	); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	return gormDB, nil

}

func (d *DBStore) GetLatestChatRecord(headers frontend.HeadersMeta, ctx context.Context) (*dbtables.ChatRecord, error) {
	record, err := gorm.G[dbtables.ChatRecord](d.GormDB).
		Where("user_id = ? AND chat_id = ?", headers.UserID, headers.ChatID).
		Order("created_at desc, id desc").
		Limit(1).
		Find(ctx)

	if err != nil {
		return nil, err
	}

	if len(record) == 0 {
		return nil, nil
	}

	return &record[0], nil
}

type UsageSummary struct {
	Model        string `json:"model"`
	TotalInput   int64  `json:"total_input"`
	TotalOutput  int64  `json:"total_output"`
	TotalTokens  int64  `json:"total_tokens"`
	CachedTokens int64  `json:"cached_tokens"`
}

func (d *DBStore) GetUsageConsume(userID string, strat int64, end int64, ctx context.Context) ([]UsageSummary, error) {
	records, err := gorm.G[UsageSummary](d.GormDB).
		Table("user_usage").
		Select(`
               model,
               SUM(input_tokens) AS total_input,
               SUM(output_tokens) AS total_output,
               SUM(total_tokens) AS total_tokens,
               SUM(cached_tokens) AS cached_tokens
        `).
		Where("user_id = ? AND created_at >= ? AND created_at <= ?", userID, strat, end).
		Group("model").Find(ctx)

	return records, err
}

func (d *DBStore) SavePersistData[T any](ctx context.Context, persistDto *T) error {
	return gorm.G[T](d.GormDB).Create(ctx, persistDto)
}

func (d *DBStore) CloseDB() error {
	sqlDB, err := d.GormDB.DB()
	if err != nil {
		return err
	}

	return sqlDB.Close()
}

type cleanupItem struct {
	Name      provider.Name
	Retention time.Duration
}

func (d *DBStore) Cleanup(items []cleanupItem, ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("database cleanup panic",
				"panic", p,
				"stack", string(debug.Stack()),
			)
		}
	}()

	now := time.Now()
	for _, item := range items {
		cutoff := now.Add(-item.Retention).Unix()
		_, err := gorm.G[dbtables.ChatRecord](d.GormDB).
			Where("provider = ? and created_at <= ?", item.Name, cutoff).
			Delete(ctx)
		if err != nil {
			slog.Error("database cleanup failed", "provider", item.Name, "err", err)
		}
	}
}

func (d *DBStore) DBClearUp(
	ctx context.Context,
	providerConfig map[provider.Name]configstore.ProviderConfig,
) func() {

	cleanupItems := make([]cleanupItem, 0)

	for name, config := range providerConfig {
		if config.StateRetentionDays == nil {
			continue
		}

		retention := time.Duration(*config.StateRetentionDays) * time.Hour * 24
		cleanupItems = append(cleanupItems, cleanupItem{
			Name:      name,
			Retention: retention,
		})
	}

	if len(cleanupItems) == 0 {
		return nil
	}

	return func() {
		d.Cleanup(cleanupItems, ctx)

		ticker := time.NewTicker(168 * time.Hour)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():

				return

			case <-ticker.C:
				d.Cleanup(cleanupItems, ctx)
			}

		}

	}

}
