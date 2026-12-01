package angelone

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"portfoliolens/backend/internal/broker"
)

const (
	apiRoot      = "https://apiconnect.angelone.in"
	loginPath    = "/rest/auth/angelbroking/user/v1/loginByPassword"
	logoutPath   = "/rest/secure/angelbroking/user/v1/logout"
	holdingsPath = "/rest/secure/angelbroking/portfolio/v1/getAllHolding"
	quotePath    = "/rest/secure/angelbroking/market/v1/quote"
)

type Config struct {
	APIKey, LocalIP, PublicIP, MACAddress string
}

type Login struct {
	ClientCode string `json:"clientcode"`
	PIN        string `json:"password"`
	TOTP       string `json:"totp"`
}

type Client struct {
	cfg           Config
	http          *http.Client
	root          string
	quoteInterval time.Duration
	quoteMu       sync.Mutex
	nextQuote     time.Time
}

func NewClient(cfg Config) *Client {
	return &Client{
		cfg:           cfg,
		root:          apiRoot,
		quoteInterval: time.Second,
		http: &http.Client{
			Timeout: 7 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) Configured() bool {
	return strings.TrimSpace(c.cfg.APIKey) != "" && c.cfg.NetworkConfigured()
}

func (cfg Config) NetworkConfigured() bool {
	mac, err := net.ParseMAC(cfg.MACAddress)
	return net.ParseIP(cfg.LocalIP) != nil && net.ParseIP(cfg.PublicIP) != nil && err == nil && len(mac) == 6
}

// Session belongs to one authenticated account. Start a new Session to reconnect.
type Session struct {
	client     *Client
	clientCode string
	config     Config
	token      string
}

func (c *Client) Connect(ctx context.Context, login Login) (broker.Session, error) {
	session, err := c.ConnectWithSetup(ctx, login, c.cfg)
	if err != nil {
		return nil, err
	}
	return session, nil
}

// ConnectWithSetup uses the backend network settings. Older saved records
// can supply those headers when the backend has no network settings.
func (c *Client) ConnectWithSetup(ctx context.Context, login Login, cfg Config) (*Session, error) {
	cfg, err := c.sessionConfig(cfg)
	if err != nil {
		return nil, err
	}
	login.ClientCode = strings.TrimSpace(login.ClientCode)
	if login.ClientCode == "" || login.PIN == "" || len(login.TOTP) != 6 ||
		strings.Trim(login.TOTP, "0123456789") != "" {
		return nil, broker.ErrLogin
	}
	raw, err := c.request(ctx, http.MethodPost, loginPath, cfg, "", login)
	if err != nil {
		return nil, err
	}
	var data struct {
		Token string `json:"jwtToken"`
	}
	if json.Unmarshal(raw, &data) != nil || data.Token == "" ||
		strings.ContainsAny(data.Token, " \t\r\n") {
		return nil, broker.ErrBroker
	}
	return &Session{client: c, clientCode: login.ClientCode, config: cfg, token: data.Token}, nil
}

func (c *Client) sessionConfig(cfg Config) (Config, error) {
	if c.cfg.LocalIP != "" || c.cfg.PublicIP != "" || c.cfg.MACAddress != "" {
		cfg.LocalIP, cfg.PublicIP, cfg.MACAddress = c.cfg.LocalIP, c.cfg.PublicIP, c.cfg.MACAddress
	}
	if !cfg.NetworkConfigured() || strings.TrimSpace(cfg.APIKey) == "" {
		return Config{}, broker.ErrSetup
	}
	return cfg, nil
}

func (s *Session) AccessToken() string { return s.token }

func (c *Client) Resume(clientCode, token string, cfg Config) (*Session, error) {
	cfg, err := c.sessionConfig(cfg)
	if err != nil {
		return nil, err
	}
	if clientCode == "" || token == "" || strings.ContainsAny(token, " \t\r\n") {
		return nil, broker.ErrExpired
	}
	return &Session{client: c, clientCode: clientCode, config: cfg, token: token}, nil
}

func (s *Session) Logout(ctx context.Context) error {
	_, err := s.client.request(ctx, http.MethodPost, logoutPath, s.config, s.token, struct {
		ClientCode string `json:"clientcode"`
	}{s.clientCode})
	return err
}

func (c *Client) request(ctx context.Context, method, path string, cfg Config, token string, payload any) (json.RawMessage, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, broker.ErrBroker
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.root+path, body)
	if err != nil {
		return nil, broker.ErrBroker
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-PrivateKey", cfg.APIKey)
	req.Header.Set("X-UserType", "USER")
	req.Header.Set("X-SourceID", "WEB")
	req.Header.Set("X-ClientLocalIP", cfg.LocalIP)
	req.Header.Set("X-ClientPublicIP", cfg.PublicIP)
	req.Header.Set("X-MACAddress", cfg.MACAddress)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// HTTP errors can contain private request or response details.
		return nil, broker.ErrBroker
	}
	defer resp.Body.Close()

	const maxResponse = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return nil, broker.ErrBroker
	}
	var envelope struct {
		Status    *bool           `json:"status"`
		Success   *bool           `json:"success"`
		ErrorCode string          `json:"errorcode"`
		Data      json.RawMessage `json:"data"`
	}
	valid := json.Unmarshal(data, &envelope) == nil
	if token != "" {
		switch envelope.ErrorCode {
		case "AG8001", "AG8002", "AG8003", "AB1010", "AB1011":
			return nil, broker.ErrExpired
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, broker.ErrExpired
		}
	}
	if path == loginPath {
		switch envelope.ErrorCode {
		case "AB1000", "AB1001", "AB1002", "AB1032", "AB1050":
			return nil, broker.ErrLogin
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, broker.ErrLogin
		}
	}
	status := envelope.Status
	if status == nil {
		status = envelope.Success
	}
	if !valid || resp.StatusCode != http.StatusOK || status == nil || !*status || envelope.ErrorCode != "" {
		return nil, broker.ErrBroker
	}
	return envelope.Data, nil
}

func (c *Client) waitForQuoteSlot(ctx context.Context) error {
	c.quoteMu.Lock()
	defer c.quoteMu.Unlock()
	if delay := time.Until(c.nextQuote); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.nextQuote = time.Now().Add(c.quoteInterval)
	return nil
}
