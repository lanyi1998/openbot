package database

import (
	"fmt"
	"os"
	"strings"

	"project/internal/config"
	"project/internal/models"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DB 全局数据库连接
var DB *gorm.DB

// Connect 初始化数据库连接
func Connect() error {
	cfg := config.GlobalConfig
	if cfg == nil {
		return fmt.Errorf("config not loaded")
	}

	var err error

	switch cfg.Database.Type {
	case "sqlite":
		err = connectSQLite(cfg)
	case "postgres":
		err = connectPostgres(cfg)
	default:
		panic(fmt.Sprintf("unsupported database type: %s", cfg.Database.Type))
	}

	if err != nil {
		return fmt.Errorf("failed to connect database: %w", err)
	}

	// 自动迁移表
	if err := autoMigrate(); err != nil {
		return fmt.Errorf("failed to migrate: %w", err)
	}

	return nil
}

// connectSQLite 连接 SQLite 数据库
func connectSQLite(cfg *config.Config) error {
	// 确保 data 目录存在
	dataDir := "./data"
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return err
	}

	dsn := fmt.Sprintf(
		"%s/%s.db?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on&_synchronous=NORMAL",
		dataDir,
		cfg.Database.Name,
	)

	var err error
	DB, err = gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(gormLogLevel(cfg.Database.Level)),
	})
	if err != nil {
		return err
	}

	// 获取 sql.DB 设置连接池
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetMaxOpenConns(1)

	return nil
}

// connectPostgres 连接 PostgreSQL 数据库
func connectPostgres(cfg *config.Config) error {
	dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		cfg.Database.Host,
		cfg.Database.Port,
		cfg.Database.User,
		cfg.Database.Password,
		cfg.Database.Name,
	)

	var err error
	DB, err = gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(gormLogLevel(cfg.Database.Level)),
	})
	if err != nil {
		return err
	}

	// 获取 sql.DB 设置连接池
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)

	return nil
}

// autoMigrate 自动迁移数据库表
func autoMigrate() error {
	if err := DB.AutoMigrate(models.Models...); err != nil {
		return err
	}
	if err := migrateChannelDeliveries(DB); err != nil {
		return err
	}
	if err := backfillMessageTypes(DB); err != nil {
		return err
	}
	if err := ensureAdminAccount(DB); err != nil {
		return err
	}
	var account models.AdminAccount
	if err := DB.First(&account, 1).Error; err == nil && !account.MustChangePassword &&
		bcrypt.CompareHashAndPassword([]byte(account.Password), []byte("openbot")) == nil {
		return DB.Model(&account).Update("must_change_password", true).Error
	}
	return nil
}

func backfillMessageTypes(db *gorm.DB) error {
	triggers := db.Model(&models.BotRun{}).Select("message_id").Where("routine_id <> ''")
	if err := db.Model(&models.BotMessage{}).Where("type IS NULL OR type = ''").
		Update("type", gorm.Expr("CASE WHEN role = ? AND id IN (?) THEN ? ELSE ? END",
			"user", triggers, models.MessageTypeRoutine, models.MessageTypeNormal)).Error; err != nil {
		return err
	}
	groupTriggers := db.Model(&models.GroupRun{}).Select("trigger_message_id").Where("routine_id <> ''")
	return db.Model(&models.GroupMessage{}).Where("type IS NULL OR type = ''").
		Update("type", gorm.Expr("CASE WHEN id IN (?) THEN ? ELSE ? END",
			groupTriggers, models.MessageTypeRoutine, models.MessageTypeNormal)).Error
}

func Close() error {
	db, err := GetDB().DB()
	if err != nil {
		return err
	}
	return db.Close()
}

func gormLogLevel(level string) logger.LogLevel {
	switch strings.ToLower(level) {
	case "silent":
		return logger.Silent
	case "error":
		return logger.Error
	case "warn":
		return logger.Warn
	case "info":
		return logger.Info
	default:
		panic("unkown database level error: " + level)
	}
}

// GetDB 获取数据库连接
func GetDB() *gorm.DB { return DB }

// ensureAdminAccount creates the default administrator account on first start.
func ensureAdminAccount(db *gorm.DB) error {
	var count int64
	if err := db.Model(&models.AdminAccount{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("openbot"), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return db.Create(&models.AdminAccount{ID: 1, Username: "openbot", Password: string(hash), MustChangePassword: true}).Error
}

// Preserve in-flight replies from versions that kept a single lease on BotRun.
// Clearing the legacy lease in the same transaction makes the upgrade repeatable.
func migrateChannelDeliveries(db *gorm.DB) error {
	if !db.Migrator().HasColumn("bot_runs", "delivery_at") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO channel_deliveries
 (channel_id,run_id,user_id,bot_id,channel_event,channel_route,channel_reply,delivery_at,delivery_attempts,delivery_part,created_at)
 SELECT channel_id,id,user_id,bot_id,channel_event,channel_route,channel_reply,delivery_at,
 COALESCE(delivery_attempts,0),COALESCE(delivery_part,0),COALESCE(finished_at,delivery_at)
 FROM bot_runs WHERE delivery_at IS NOT NULL AND channel_route <> ''
 ON CONFLICT (channel_id,run_id) DO NOTHING`).Error; err != nil {
			return err
		}
		return tx.Exec("UPDATE bot_runs SET delivery_at=NULL,channel_reply='',channel_route='' WHERE delivery_at IS NOT NULL").Error
	})
}
