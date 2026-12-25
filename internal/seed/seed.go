package seed

import (
	"project/internal/database"
	"project/internal/models"

	"golang.org/x/crypto/bcrypt"
)

// InitTestData 初始化开发测试数据。
func InitTestData() error {
	return seedUsers(testUsers())
}

func seedUsers(users []models.User) error {
	for i := range users {
		if err := hashSeedPassword(&users[i]); err != nil {
			return err
		}
		if err := seedUser(&users[i]); err != nil {
			return err
		}
	}
	return nil
}

func hashSeedPassword(user *models.User) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(user.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	user.Password = string(hash)
	return nil
}

func seedUser(user *models.User) error {
	return database.GetDB().
		Where("email = ?", user.Email).
		FirstOrCreate(user).Error
}

func testUsers() []models.User {
	return []models.User{
		{
			Username: "admin",
			Email:    "admin@example.com",
			Password: "123456",
			Nickname: "Administrator",
		},
		{
			Username: "demo",
			Email:    "demo@example.com",
			Password: "123456",
			Nickname: "Demo User",
		},
		{
			Username: "tester",
			Email:    "tester@example.com",
			Password: "123456",
			Nickname: "Test User",
		},
	}
}
