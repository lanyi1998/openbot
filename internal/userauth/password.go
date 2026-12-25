package userauth

import (
	"errors"
	"strings"

	"project/internal/models"
	"project/internal/repositories"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var ErrInvalidCredentials = errors.New("invalid credentials")

func Authenticate(login, password string) (*models.User, error) {
	if strings.TrimSpace(login) == "" || password == "" {
		return nil, ErrInvalidCredentials
	}
	repo := repositories.NewUserRepository()
	user, err := findUser(repo, strings.TrimSpace(login))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if user.IsDelete || user.Password == "" {
		return nil, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) != nil {
		return nil, ErrInvalidCredentials
	}
	return user, nil
}

func findUser(repo *repositories.UserRepository, login string) (*models.User, error) {
	if strings.Contains(login, "@") {
		return repo.GetByEmail(login)
	}
	return repo.GetByUsername(login)
}
