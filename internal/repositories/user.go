package repositories

import (
	"time"

	"project/internal/database"
	"project/internal/models"
)

// UserRepository 用户仓储
type UserRepository struct{}

// NewUserRepository 创建用户仓储实例
func NewUserRepository() *UserRepository {
	return &UserRepository{}
}

// Create 创建用户
func (r *UserRepository) Create(user *models.User) error {
	return database.GetDB().Create(user).Error
}

// GetByID 根据 ID 获取用户
func (r *UserRepository) GetByID(id uint) (*models.User, error) {
	var user models.User
	err := database.GetDB().First(&user, id).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// GetByUsername 根据用户名获取用户
func (r *UserRepository) GetByUsername(username string) (*models.User, error) {
	var user models.User
	err := database.GetDB().Where("username = ?", username).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// GetByEmail 根据邮箱获取用户
func (r *UserRepository) GetByEmail(email string) (*models.User, error) {
	var user models.User
	err := database.GetDB().Where("email = ?", email).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *UserRepository) List(offset, limit int) ([]models.User, int64, error) {
	var users []models.User
	total, err := r.Count()
	if err != nil {
		return nil, 0, err
	}
	err = database.GetDB().Offset(offset).Limit(limit).Order("id DESC").Find(&users).Error
	return users, total, err
}

func (r *UserRepository) Count() (int64, error) {
	var count int64
	err := database.GetDB().Model(&models.User{}).Count(&count).Error
	return count, err
}

// CountRegisteredBetween 统计指定时间区间内注册的用户。
func (r *UserRepository) CountRegisteredBetween(start, end time.Time) (int64, error) {
	var count int64
	err := database.GetDB().Model(&models.User{}).
		Where("created_at >= ? AND created_at < ?", start, end).
		Count(&count).Error
	return count, err
}

// Update 更新用户
func (r *UserRepository) Update(user *models.User) error {
	return database.GetDB().Save(user).Error
}

func (r *UserRepository) UpdateTimeZone(id uint64, zone string) error {
	return database.GetDB().Model(&models.User{}).Where("id = ?", id).Update("time_zone", zone).Error
}

func (r *UserRepository) UpdatePassword(id uint64, passwordHash string) error {
	return database.GetDB().Model(&models.User{}).Where("id = ?", id).Update("password", passwordHash).Error
}

// Delete 删除用户
func (r *UserRepository) Delete(id uint) error {
	return database.GetDB().Delete(&models.User{}, id).Error
}
