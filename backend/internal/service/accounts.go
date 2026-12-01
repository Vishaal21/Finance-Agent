package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"portfoliolens/backend/internal/repository"
)

var ErrAppLogin = errors.New("app sign-in rejected")

type AccountRepository interface {
	CreateAccount(context.Context, string, []byte) (repository.User, error)
	AccountPassword(context.Context, string) (repository.User, []byte, error)
	SaveBrokerCredentials(context.Context, int64, string, repository.BrokerCredentials) error
	LoadBrokerCredentials(context.Context, int64, string) (repository.BrokerCredentials, error)
	CompareAndSwapBrokerCredentials(context.Context, int64, string, repository.BrokerCredentials, repository.BrokerCredentials) error
	DeleteBrokerCredentials(context.Context, int64, string) error
}

type Accounts struct {
	repo          AccountRepository
	conversations ConversationStore
	dummyHash     []byte
}

func NewAccounts(repo AccountRepository) (*Accounts, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte("unused account placeholder"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	conversations, _ := repo.(ConversationStore)
	return &Accounts{repo: repo, conversations: conversations, dummyHash: hash}, nil
}

func (a *Accounts) Register(ctx context.Context, email, password string) (repository.User, error) {
	email = strings.TrimSpace(email)
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 || len(password) < 12 || len(password) > 72 {
		return repository.User{}, repository.ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return repository.User{}, repository.ErrUnavailable
	}
	return a.repo.CreateAccount(ctx, email, hash)
}

func (a *Accounts) SignIn(ctx context.Context, email, password string) (repository.User, error) {
	if len(password) < 12 || len(password) > 72 {
		return repository.User{}, ErrAppLogin
	}
	user, hash, err := a.repo.AccountPassword(ctx, email)
	if errors.Is(err, repository.ErrNotFound) {
		_ = bcrypt.CompareHashAndPassword(a.dummyHash, []byte(password))
		return repository.User{}, ErrAppLogin
	}
	if err != nil {
		return repository.User{}, err
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil {
		return repository.User{}, ErrAppLogin
	}
	return user, nil
}

func (a *Accounts) BrokerSetup(ctx context.Context, userID int64) (repository.BrokerCredentials, error) {
	return a.repo.LoadBrokerCredentials(ctx, userID, repository.AngelOne)
}

func (a *Accounts) SaveBrokerSetup(ctx context.Context, userID int64, setup repository.BrokerCredentials) error {
	setup.ClientCode = strings.TrimSpace(setup.ClientCode)
	setup.APIKey = strings.TrimSpace(setup.APIKey)
	if len(setup.ClientCode) > 64 || len(setup.APIKey) > 512 || strings.ContainsAny(setup.APIKey, " \t\r\n") {
		return repository.ErrInvalid
	}
	return a.repo.SaveBrokerCredentials(ctx, userID, repository.AngelOne, setup)
}

func (a *Accounts) RemoveBrokerSetup(ctx context.Context, userID int64) error {
	return a.repo.DeleteBrokerCredentials(ctx, userID, repository.AngelOne)
}
