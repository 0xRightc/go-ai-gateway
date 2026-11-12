package database

import (
	"context"
	"fmt"
	"go-ai-gateway/internal/database/dbtables"
	"go-ai-gateway/internal/schemas"
	"net/url"
	"os"
	"path/filepath"
	"runtime"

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
		return nil, fmt.Errorf("data 执行目录创建失败: %w", err)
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

func (d *DBStore) GetLatestChatRecord(headers schemas.WebUIHeaders, ctx context.Context) (dbtables.ChatRecord, error) {
	return gorm.G[dbtables.ChatRecord](d.GormDB).
		Where("user_id = ? AND chat_id = ?", headers.UserID, headers.ChatID).
		Order("created_at desc, id desc").
		First(ctx)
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
