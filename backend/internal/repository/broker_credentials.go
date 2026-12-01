package repository

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
)

const AngelOne = "angel-one"

type BrokerCredentials struct {
	ClientCode  string `json:"-"`
	APIKey      string `json:"-"`
	LocalIP     string `json:"-"`
	PublicIP    string `json:"-"`
	MACAddress  string `json:"-"`
	AccessToken string `json:"-"`
	BrowserID   string `json:"-"`
	ExpiresAt   int64  `json:"-"`
}

func (BrokerCredentials) String() string   { return "[redacted broker credentials]" }
func (BrokerCredentials) GoString() string { return "[redacted broker credentials]" }

type credentialPayload struct {
	ClientCode  string `json:"client_code"`
	APIKey      string `json:"api_key"`
	LocalIP     string `json:"local_ip,omitempty"`
	PublicIP    string `json:"public_ip,omitempty"`
	MACAddress  string `json:"mac_address,omitempty"`
	AccessToken string `json:"access_token,omitempty"`
	BrowserID   string `json:"browser_id,omitempty"`
	ExpiresAt   int64  `json:"expires_at,omitempty"`
}

func (p *Postgres) SaveBrokerCredentials(ctx context.Context, userID int64, broker string, credentials BrokerCredentials) error {
	if !validBrokerOwner(userID, broker) || strings.TrimSpace(credentials.ClientCode) == "" ||
		strings.TrimSpace(credentials.APIKey) == "" {
		return ErrInvalid
	}
	encrypted, err := p.encryptSetup(userID, broker, credentials)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(ctx, `
		INSERT INTO broker_credentials (user_id, broker, encrypted_credentials)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, broker) DO UPDATE
		SET encrypted_credentials = EXCLUDED.encrypted_credentials, updated_at = CURRENT_TIMESTAMP
	`, userID, broker, encrypted)
	return storageError(err)
}

func (p *Postgres) encryptSetup(userID int64, broker string, credentials BrokerCredentials) ([]byte, error) {
	plaintext, err := json.Marshal(credentialPayload(credentials))
	if err != nil {
		return nil, ErrCredentials
	}
	nonce := make([]byte, p.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, ErrCredentials
	}
	return p.cipher.Seal(nonce, nonce, plaintext, brokerScope(userID, broker)), nil
}

func (p *Postgres) LoadBrokerCredentials(ctx context.Context, userID int64, broker string) (BrokerCredentials, error) {
	data, err := p.readEncrypted(ctx, userID, broker)
	if err != nil {
		return BrokerCredentials{}, err
	}
	return p.decryptSetup(userID, broker, data)
}

func (p *Postgres) readEncrypted(ctx context.Context, userID int64, broker string) ([]byte, error) {
	if !validBrokerOwner(userID, broker) {
		return nil, ErrInvalid
	}
	var encrypted []byte
	err := p.db.QueryRowContext(ctx, `
		SELECT encrypted_credentials FROM broker_credentials
		WHERE user_id = $1 AND broker = $2
	`, userID, broker).Scan(&encrypted)
	if err != nil {
		return nil, storageError(err)
	}
	return encrypted, nil
}

func (p *Postgres) decryptSetup(userID int64, broker string, encrypted []byte) (BrokerCredentials, error) {
	size := p.cipher.NonceSize()
	if len(encrypted) <= size+p.cipher.Overhead() {
		return BrokerCredentials{}, ErrCredentials
	}
	plaintext, err := p.cipher.Open(nil, encrypted[:size], encrypted[size:], brokerScope(userID, broker))
	if err != nil {
		return BrokerCredentials{}, ErrCredentials
	}
	var payload credentialPayload
	if err := json.Unmarshal(plaintext, &payload); err != nil || payload.ClientCode == "" || payload.APIKey == "" {
		return BrokerCredentials{}, ErrCredentials
	}
	return BrokerCredentials(payload), nil
}

func (p *Postgres) DeleteBrokerCredentials(ctx context.Context, userID int64, broker string) error {
	if !validBrokerOwner(userID, broker) {
		return ErrInvalid
	}
	_, err := p.db.ExecContext(ctx, `
		DELETE FROM broker_credentials WHERE user_id = $1 AND broker = $2
	`, userID, broker)
	return storageError(err)
}

func validBrokerOwner(userID int64, broker string) bool {
	return userID > 0 && broker == AngelOne
}

func brokerScope(userID int64, broker string) []byte {
	// Bind the ciphertext to its row so moving it to a different user or
	// broker cannot grant access to the original credentials.
	return []byte(fmt.Sprintf("portfolio-lens:broker:v1:%d:%s", userID, broker))
}

// CompareAndSwapBrokerCredentials prevents an old login or logout from replacing a newer setup.
func (p *Postgres) CompareAndSwapBrokerCredentials(ctx context.Context, userID int64, broker string, before, after BrokerCredentials) error {
	original, err := p.readEncrypted(ctx, userID, broker)
	if err != nil {
		return err
	}
	current, err := p.decryptSetup(userID, broker, original)
	if err != nil {
		return err
	}
	if current != before {
		return ErrConflict
	}
	updated, err := p.encryptSetup(userID, broker, after)
	if err != nil {
		return err
	}
	result, err := p.db.ExecContext(ctx, `UPDATE broker_credentials SET encrypted_credentials=$1, updated_at=CURRENT_TIMESTAMP WHERE user_id=$2 AND broker=$3 AND encrypted_credentials=$4`, updated, userID, broker, original)
	if err != nil {
		return storageError(err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return ErrUnavailable
	}
	if count != 1 {
		return ErrConflict
	}
	return nil
}
