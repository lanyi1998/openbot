package repositories

// 直接实例化使用，无需全局注册
// 使用方式（在 controller 或 service 中）：
//
//	repo := NewUserRepository()
//	user, err := repo.GetByID(1)
