package service

import (
	"context"
	"errors"
	"time"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/broker/angelone"
	"portfoliolens/backend/internal/portfolio"
	"portfoliolens/backend/internal/repository"
)

var (
	ErrSavedSetupIncomplete = errors.New("saved broker network setup is incomplete")
	ErrSavedSetupMissing    = errors.New("saved broker setup is missing")
	ErrSavedSetupUnreadable = errors.New("the saved broker session could not be read or updated")
)

type SavedAngelOne struct {
	accounts  *Accounts
	client    *angelone.Client
	userID    int64
	browserID string
}

func NewSavedAngelOne(accounts *Accounts, client *angelone.Client, userID int64, browserID string) SavedAngelOne {
	return SavedAngelOne{accounts: accounts, client: client, userID: userID, browserID: browserID}
}

func (s SavedAngelOne) Configured() bool { return true }

func brokerConfig(setup repository.BrokerCredentials) angelone.Config {
	return angelone.Config{APIKey: setup.APIKey, LocalIP: setup.LocalIP, PublicIP: setup.PublicIP, MACAddress: setup.MACAddress}
}

func (s SavedAngelOne) Connect(ctx context.Context, login angelone.Login) (broker.Session, error) {
	setup, err := s.accounts.BrokerSetup(ctx, s.userID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrSavedSetupMissing
	}
	if err != nil {
		return nil, ErrSavedSetupUnreadable
	}
	if setup.BrowserID == s.browserID && setup.AccessToken != "" {
		if err := s.clearToken(ctx, setup); err != nil {
			return nil, err
		}
		setup = withoutToken(setup)
	}
	login.ClientCode = setup.ClientCode
	session, err := s.client.ConnectWithSetup(ctx, login, brokerConfig(setup))
	if errors.Is(err, broker.ErrSetup) {
		return nil, ErrSavedSetupIncomplete
	}
	if err != nil {
		return nil, err
	}
	next := setup
	next.AccessToken = session.AccessToken()
	next.BrowserID = s.browserID
	now := time.Now().In(time.FixedZone("India", 19800))
	next.ExpiresAt = time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location()).Unix()
	if err = s.accounts.repo.CompareAndSwapBrokerCredentials(ctx, s.userID, repository.AngelOne, setup, next); err != nil {
		_ = session.Logout(ctx)
		return nil, ErrSavedSetupUnreadable
	}
	return &savedBrokerSession{session, s, next}, nil
}

func withoutToken(setup repository.BrokerCredentials) repository.BrokerCredentials {
	setup.AccessToken, setup.BrowserID, setup.ExpiresAt = "", "", 0
	return setup
}

func (s SavedAngelOne) clearToken(ctx context.Context, setup repository.BrokerCredentials) error {
	err := s.accounts.repo.CompareAndSwapBrokerCredentials(ctx, s.userID, repository.AngelOne, setup, withoutToken(setup))
	if errors.Is(err, repository.ErrNotFound) || errors.Is(err, repository.ErrConflict) {
		return broker.ErrExpired
	}
	if err != nil {
		return ErrSavedSetupUnreadable
	}
	return nil
}

// Resume only runs for an authenticated app user with the original browser handle.
func (s SavedAngelOne) Resume(ctx context.Context) (broker.Session, error) {
	setup, err := s.accounts.BrokerSetup(ctx, s.userID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrSavedSetupUnreadable
	}
	if setup.AccessToken == "" || setup.BrowserID != s.browserID {
		return nil, nil
	}
	if time.Now().Unix() >= setup.ExpiresAt {
		if err = s.clearToken(ctx, setup); err != nil && !errors.Is(err, broker.ErrExpired) {
			return nil, err
		}
		return nil, broker.ErrExpired
	}
	session, err := s.client.Resume(setup.ClientCode, setup.AccessToken, brokerConfig(setup))
	if err != nil {
		return nil, err
	}
	return &savedBrokerSession{session, s, setup}, nil
}

// Forget also handles sign-out before the first holdings status check after a restart.
func (s SavedAngelOne) Forget(ctx context.Context) error {
	setup, err := s.accounts.BrokerSetup(ctx, s.userID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil
	}
	if err != nil {
		return ErrSavedSetupUnreadable
	}
	if setup.AccessToken == "" || setup.BrowserID != s.browserID {
		return nil
	}
	if err = s.clearToken(ctx, setup); err != nil {
		if errors.Is(err, broker.ErrExpired) {
			return nil
		}
		return err
	}
	if session, err := s.client.Resume(setup.ClientCode, setup.AccessToken, brokerConfig(setup)); err == nil {
		if err = session.Logout(ctx); err != nil && !errors.Is(err, broker.ErrExpired) {
			return broker.ErrBroker
		}
	}
	return nil
}

type savedBrokerSession struct {
	session *angelone.Session
	owner   SavedAngelOne
	setup   repository.BrokerCredentials
}

func (s *savedBrokerSession) FetchSnapshot(ctx context.Context) (portfolio.Snapshot, error) {
	return callSavedBroker(ctx, s, s.session.FetchSnapshot)
}

func (s *savedBrokerSession) FetchEquityQuote(ctx context.Context, exchange, symbol string) (broker.EquityQuote, error) {
	return callSavedBroker(ctx, s, func(ctx context.Context) (broker.EquityQuote, error) {
		return s.session.FetchEquityQuote(ctx, exchange, symbol)
	})
}

// Check the saved account and session for all authenticated broker reads.
func callSavedBroker[T any](ctx context.Context, s *savedBrokerSession, fetch func(context.Context) (T, error)) (T, error) {
	var result T
	current, err := s.owner.accounts.BrokerSetup(ctx, s.owner.userID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && current != s.setup) {
		return result, broker.ErrExpired
	}
	if err != nil {
		return result, ErrSavedSetupUnreadable
	}
	if time.Now().Unix() >= current.ExpiresAt {
		err = broker.ErrExpired
	} else {
		result, err = fetch(ctx)
	}
	if errors.Is(err, broker.ErrExpired) {
		if clearErr := s.owner.clearToken(ctx, current); clearErr != nil && !errors.Is(clearErr, broker.ErrExpired) {
			return result, clearErr
		}
	}
	return result, err
}

func (s *savedBrokerSession) Logout(ctx context.Context) error {
	err := s.owner.clearToken(ctx, s.setup)
	// A concurrent replacement must keep its broker session.
	if err != nil {
		return err
	}
	return s.session.Logout(ctx)
}
