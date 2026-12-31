// Package channels connects owner-only personal chat transports to OpenBot.
package channels

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"

	"project/internal/attachments"
	"project/internal/bots"
	"project/internal/credentials"
	"project/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrExpired = errors.New("channel login expired")

// State and Route are opaque to the host. Only the adapter interprets them.
type Login struct {
	State   string
	QR      string
	Status  string
	Account string
}

// Message.ID must be stable across redeliveries within an account. Route
// encodes the exact conversation, sender and reply context needed by Send.
type Message struct {
	Files           []Attachment
	ID, Text, Route string
}

// A Plugin is shared by all bindings of one kind. Login advances an
// encrypted challenge until it returns an Account. Receive must emit only
// authorized owner messages and honor cancellation. A scheduled result can have an empty route before the first owner message.
// Send may be retried
// with the same ID and must never fall back to a different conversation.
type Plugin interface {
	Name() string
	Login(ctx context.Context, state, code string) (Login, error)
	Receive(ctx context.Context, state, cursor string) ([]Message, string, error)
	Send(ctx context.Context, state, route, id, text string) error
}

// Attachments are fetched only after the host checks the event ID.
type Attachment struct {
	Name  string
	Fetch func(context.Context) ([]byte, error)
}

type FileSender interface {
	SendFile(ctx context.Context, state, route, id, name, mime string, data []byte) error
}

type Manager struct {
	files   attachments.Service
	db      *gorm.DB
	key     string
	wake    func()
	plugins map[string]Plugin
}

func New(db *gorm.DB, key string, wake func(), files attachments.Service, plugins map[string]Plugin) *Manager {
	return &Manager{db: db, key: key, wake: wake, files: files, plugins: plugins}
}

type View struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	ID     string `json:"id"`
	Status string `json:"status"`
	QR     string `json:"qr,omitempty"`
}

func (m *Manager) List(user uint64, bot string) ([]View, error) {
	var rows []models.ChannelBinding
	if err := m.db.Select("id", "kind", "status").Where("bot_id = ? AND user_id = ?", bot, user).Find(&rows).Error; err != nil {
		return nil, err
	}
	views := []View{}
	for kind, p := range m.plugins {
		v := View{Kind: kind, Name: p.Name(), Status: "off"}
		for _, row := range rows {
			if row.Kind == kind {
				v.ID = row.ID
				v.Status = row.Status
			}
		}
		views = append(views, v)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Kind < views[j].Kind })
	return views, nil
}

func digest(scope, value string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(scope+"\x00"+value)))
}

func (m *Manager) Change(ctx context.Context, user uint64, bot, kind, id, action, code string) (View, error) {
	p := m.plugins[kind]
	if p == nil || m.key == "" {
		return View{}, bots.ErrInvalid
	}
	var row models.ChannelBinding
	v := View{Kind: kind, Name: p.Name(), Status: "off"}
	var state string
	if id != "" {
		if err := m.db.Where("user_id = ? AND bot_id = ? AND kind = ? AND id = ?", user, bot, kind, id).First(&row).Error; err != nil {
			return v, err
		}
		switch action {
		case "unbind":
			return v, m.db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Delete(&row).Error; err != nil {
					return err
				}
				if err := tx.Where("channel_id = ?", row.ID).Delete(&models.ChannelDelivery{}).Error; err != nil {
					return err
				}
				return tx.Model(&models.BotRun{}).Where("channel_id = ?", row.ID).Update("channel_route", "").Error
			})
		case "pause", "resume":
			from, to := "connected", "paused"
			if action == "resume" {
				from, to = to, from
			}
			if row.Status != from {
				return v, bots.ErrConflict
			}
			v.ID, v.Status = id, to
			result := m.db.Model(&row).Where("status = ?", from).Update("status", to)
			if result.Error == nil && result.RowsAffected == 0 {
				return v, bots.ErrConflict
			}
			return v, result.Error
		case "poll":
			if row.Account != nil || row.Status == "expired" || (row.Status == "verify" && code == "") {
				return v, bots.ErrConflict
			}
			var err error
			state, err = credentials.Decrypt(m.key, "channel:"+id, row.Secret)
			if err != nil {
				return v, err
			}
		default:
			return v, bots.ErrInvalid
		}
	} else if action == "bind" {
		row = models.ChannelBinding{ID: uuid.NewString(), UserID: user, BotID: bot, Kind: kind}
	} else {
		return v, bots.ErrInvalid
	}

	result, err := p.Login(ctx, state, code)
	if errors.Is(err, ErrExpired) {
		result = Login{Status: "expired"}
	} else if err != nil {
		return v, err
	}
	secret, err := credentials.Encrypt(m.key, "channel:"+row.ID, result.State)
	if err != nil {
		return v, err
	}
	if result.Account != "" {
		account := digest(kind, result.Account)
		row.Account = &account
		result.Status = "connected"
	}
	row.Secret, row.Status = secret, result.Status
	v.ID, v.QR, v.Status = row.ID, result.QR, row.Status
	err = m.db.Transaction(func(tx *gorm.DB) error {
		if _, err := (bots.Store{DB: tx.Clauses(clause.Locking{Strength: "UPDATE"})}).Bot(user, bot); err != nil {
			return err
		}
		var count int64
		if row.Account != nil {
			if err := tx.Model(&models.ChannelBinding{}).Where("account = ?", *row.Account).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return bots.ErrConflict
			}
		}
		if id == "" {
			if err := tx.Model(&models.ChannelBinding{}).Where("bot_id = ? AND kind = ?", bot, kind).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return bots.ErrConflict
			}
			return tx.Create(&row).Error
		}
		update := tx.Model(&row).Where("account IS NULL AND status <> ?", "expired").Updates(map[string]any{"account": row.Account, "secret": secret, "status": row.Status})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected == 0 {
			return bots.ErrConflict
		}
		return nil
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return v, bots.ErrConflict
	}
	return v, err
}

func (m *Manager) accept(ctx context.Context, b models.ChannelBinding, events []Message, cursor string) error {
	inputs, cleanup, err := m.prepare(ctx, b, events)
	if err != nil {
		return err
	}
	err = m.db.Transaction(func(tx *gorm.DB) error {
		var current models.ChannelBinding
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND status = ? AND cursor = ?", b.ID, "connected", b.Cursor).First(&current).Error; err != nil {
			return err
		}
		for _, input := range inputs {
			if err := bots.EnqueueChannel(tx, b, input); err != nil {
				return err
			}
		}
		updates := map[string]any{"cursor": cursor}
		if len(inputs) > 0 {
			last := inputs[len(inputs)-1]
			updates["last_event"], updates["last_route"] = last.Event, last.Route
		}
		return tx.Model(&current).Updates(updates).Error
	})
	if err != nil {
		cleanup()
	} else if len(inputs) > 0 {
		m.wake()
	}
	return err
}
