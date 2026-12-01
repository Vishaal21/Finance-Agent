package repository

import (
	"context"
	"strings"
)

func (p *Postgres) CreateAccount(ctx context.Context, email string, hash []byte) (User, error) {
	user := User{Email: strings.ToLower(strings.TrimSpace(email))}
	if user.Email == "" || len(hash) == 0 {
		return User{}, ErrInvalid
	}
	err := p.db.QueryRowContext(ctx, `
		INSERT INTO users (email, password_hash) VALUES ($1, $2)
		RETURNING id
	`, user.Email, hash).Scan(&user.ID)
	if err != nil {
		return User{}, storageError(err)
	}
	return user, nil
}

func (p *Postgres) AccountPassword(ctx context.Context, identifier string) (User, []byte, error) {
	identifier = strings.ToLower(strings.TrimSpace(identifier))
	var user User
	var hash []byte
	err := p.db.QueryRowContext(ctx, `
		SELECT id, email, COALESCE(username, ''), password_hash FROM users
		WHERE (email = $1 OR lower(username) = $1) AND password_hash IS NOT NULL
	`, identifier).Scan(&user.ID, &user.Email, &user.Username, &hash)
	if err != nil {
		return User{}, nil, storageError(err)
	}
	return user, hash, nil
}
