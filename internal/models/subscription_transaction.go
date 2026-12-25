package models

import "time"

// SubscriptionTransaction 保存 Apple IAP 每一笔交易历史。
// 该表用于幂等处理、审计追踪、退款排查和 App Store Server Notifications 回放。
type SubscriptionTransaction struct {
	ID uint64 `gorm:"primaryKey" json:"id"`

	// UserID 和 SubscriptionID 关联本系统用户与当前订阅状态。
	UserID         uint   `gorm:"index" json:"user_id"`
	SubscriptionID uint64 `gorm:"index" json:"subscription_id"`

	// TransactionID 是 Apple 单笔交易唯一 ID，用于保证重复通知不会重复入库。
	ProductID             string `gorm:"size:128;index;not null" json:"product_id"`
	TransactionID         string `gorm:"size:128;uniqueIndex;not null" json:"transaction_id"`
	OriginalTransactionID string `gorm:"size:128;index;not null" json:"original_transaction_id"`
	WebOrderLineItemID    string `gorm:"size:128;index" json:"web_order_line_item_id"`
	AppAccountToken       string `gorm:"size:128;index" json:"app_account_token"`

	// Environment 保存交易发生环境，Sandbox 和 Production 必须分开处理。
	Environment string `gorm:"size:32;index;not null" json:"environment"`
	// Type 和 InAppOwnershipType 记录 Apple 交易类型和权益来源。
	Type               string `gorm:"size:64;index" json:"type"`
	InAppOwnershipType string `gorm:"size:64" json:"in_app_ownership_type"`

	// PurchaseDate、ExpiresDate 用于还原每个订阅周期的开始和结束时间。
	PurchaseDate         uint64 `gorm:"index" json:"purchase_date"`
	OriginalPurchaseDate uint64 `json:"original_purchase_date"`
	ExpiresDate          uint64 `gorm:"index" json:"expires_date"`

	// RevocationDate 和 RevocationReason 用于记录退款、撤销、家庭共享失效等事件。
	RevocationDate   uint64 `json:"revocation_date"`
	RevocationReason int    `json:"revocation_reason"`
	IsUpgraded       bool   `json:"is_upgraded"`

	// OfferType 和 OfferIdentifier 保留当笔交易使用的订阅优惠信息。
	OfferType       int    `json:"offer_type"`
	OfferIdentifier string `gorm:"size:128" json:"offer_identifier"`

	// NotificationUUID、NotificationType 和 Subtype 保存触发本次写入的 Apple 通知信息。
	NotificationUUID string `gorm:"size:128;index" json:"notification_uuid"`
	NotificationType string `gorm:"size:64;index" json:"notification_type"`
	Subtype          string `gorm:"size:64;index" json:"subtype"`

	// SignedTransactionInfo、SignedRenewalInfo 和 RawPayload 保留 Apple 原始数据，便于后续排查。
	SignedTransactionInfo string `gorm:"type:text" json:"-"`
	SignedRenewalInfo     string `gorm:"type:text" json:"-"`
	RawPayload            string `gorm:"type:text" json:"-"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *SubscriptionTransaction) TableName() string {
	return "subscription_transactions"
}
