package models

import "time"

// Subscription 保存用户当前 Apple IAP 订阅状态。
// 该表只保留每条原始订阅链路的最新权益状态，用于快速判断用户是否有会员权限。
type Subscription struct {
	ID uint64 `gorm:"primaryKey" json:"id"`

	// UserID 绑定本系统用户，允许一个用户存在多个订阅链路。
	UserID uint `gorm:"index;not null" json:"user_id"`
	// ProductID 是 App Store Connect 中配置的订阅商品 ID，同一商品可被多个用户购买。
	ProductID string `gorm:"size:128;index;not null" json:"product_id"`
	// OriginalTransactionID 标识 Apple 侧同一条自动续订订阅链路，当前状态表中保持唯一。
	OriginalTransactionID string `gorm:"size:128;uniqueIndex;not null" json:"original_transaction_id"`
	// LatestTransactionID 指向当前已处理的最新交易，便于和交易历史表关联排查。
	LatestTransactionID string `gorm:"size:128;uniqueIndex" json:"latest_transaction_id"`
	// WebOrderLineItemID 是 Apple 自动续订订阅的订单线标识。
	WebOrderLineItemID string `gorm:"size:128;index" json:"web_order_line_item_id"`
	// AppAccountToken 是客户端传给 Apple 的账号绑定标识，用于校验交易归属。
	AppAccountToken string `gorm:"size:128;index" json:"app_account_token"`

	// Environment 区分 Sandbox 和 Production，避免测试交易污染正式权益。
	Environment string `gorm:"size:32;index;not null" json:"environment"`
	// Status 保存 Apple 返回的订阅状态，便于处理过期、重试、宽限期等场景。
	Status int `gorm:"index" json:"status"`

	// OriginalPurchaseDate 是原始购买时间戳，PurchaseDate 是最新交易购买时间戳。
	OriginalPurchaseDate uint64 `json:"original_purchase_date"`
	PurchaseDate         uint64 `json:"purchase_date"`
	// ExpiresDate 是当前权益过期时间戳，是判断订阅是否有效的核心字段。
	ExpiresDate uint64 `gorm:"index" json:"expires_date"`

	// AutoRenewStatus 表示是否自动续订，AutoRenewProductID 表示下一周期续订商品。
	AutoRenewStatus        int    `json:"auto_renew_status"`
	AutoRenewProductID     string `gorm:"size:128" json:"auto_renew_product_id"`
	ExpirationIntent       int    `json:"expiration_intent"`
	IsInBillingRetryPeriod bool   `json:"is_in_billing_retry_period"`
	GracePeriodExpiresDate uint64 `json:"grace_period_expires_date"`

	// RevocationDate 大于 0 表示交易已退款或撤销，此时不应继续发放权益。
	RevocationDate   uint64 `json:"revocation_date"`
	RevocationReason int    `json:"revocation_reason"`

	// OfferType 和 OfferIdentifier 记录促销、试用、优惠码等订阅优惠信息。
	OfferType       int    `json:"offer_type"`
	OfferIdentifier string `gorm:"size:128" json:"offer_identifier"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Subscription) TableName() string {
	return "subscriptions"
}

func (s *Subscription) IsActive(now uint64) bool {
	if s.RevocationDate > 0 {
		return false
	}
	return s.ExpiresDate > now || s.GracePeriodExpiresDate > now
}
