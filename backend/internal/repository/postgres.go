// Package repository persists Portfolio Lens users and broker setup in Postgres.
// Callers must get the user ID from a verified app session before accessing setup.
package repository

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"errors"
	"strings"

	"github.com/lib/pq"
)

var (
	ErrConfig      = errors.New("Postgres storage requires a database URL and a 32-byte encryption key")
	ErrInvalid     = errors.New("invalid storage input")
	ErrNotFound    = errors.New("record not found")
	ErrConflict    = errors.New("user already exists")
	ErrUnavailable = errors.New("Postgres storage operation failed")
	ErrCredentials = errors.New("saved broker credentials could not be read")
)

type Postgres struct {
	db     *sql.DB
	cipher cipher.AEAD
}

// Open opens and checks the connection pool. Keep the key outside Postgres and
// retain it between process restarts so existing credentials remain readable.
func Open(ctx context.Context, databaseURL string, key []byte) (*Postgres, error) {
	if strings.TrimSpace(databaseURL) == "" || len(key) != 32 {
		return nil, ErrConfig
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrConfig
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrConfig
	}
	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		return nil, ErrUnavailable
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, storageError(err)
	}
	return &Postgres{db: db, cipher: aead}, nil
}

func (p *Postgres) Close() error {
	return storageError(p.db.Close())
}

type User struct {
	ID       int64
	Email    string
	Username string
}

func (p *Postgres) CreateUser(ctx context.Context, email string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return User{}, ErrInvalid
	}
	user := User{Email: email}
	err := p.db.QueryRowContext(ctx, `
		INSERT INTO users (email) VALUES ($1)
		RETURNING id
	`, email).Scan(&user.ID)
	if err != nil {
		return User{}, storageError(err)
	}
	return user, nil
}

func (p *Postgres) User(ctx context.Context, userID int64) (User, error) {
	if userID <= 0 {
		return User{}, ErrInvalid
	}
	user := User{ID: userID}
	if err := p.db.QueryRowContext(ctx, `SELECT email, COALESCE(username, '') FROM users WHERE id = $1`, userID).Scan(&user.Email, &user.Username); err != nil {
		return User{}, storageError(err)
	}
	return user, nil
}

func storageError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	}
	var dbError *pq.Error
	if errors.As(err, &dbError) {
		switch dbError.Code {
		case "23503":
			return ErrNotFound
		case "23505":
			return ErrConflict
		}
	}
	// Driver errors may include connection information or submitted values.
	return ErrUnavailable
}
