package api

import "net/http"

// SetAPIKey makes every request send key, which signs it in through the daemon's login
// (decisions/234).
func (c *Client) SetAPIKey(key string) { c.apiKey = key }

// AuthStatus reads GET /auth/status: whether the account exists and how this client is signed in.
func (c *Client) AuthStatus() (*AuthStatus, error) {
	var st AuthStatus
	if err := c.get("/api/v1/auth/status", &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// AuthSetup makes the account (POST /auth/setup). code is the setup code from the daemon's log,
// needed from another machine only.
func (c *Client) AuthSetup(username, password, code string) (*AuthStatus, error) {
	var st AuthStatus
	if err := c.send(http.MethodPost, "/api/v1/auth/setup", AuthCredentials{Username: username, Password: password, SetupCode: code}, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// AuthChangePassword sets a new password (PUT /auth/password). With the API key the current one
// isn't needed.
func (c *Client) AuthChangePassword(current, next string) error {
	return c.send(http.MethodPut, "/api/v1/auth/password", AuthPasswordChange{CurrentPassword: current, NewPassword: next}, nil)
}

// AuthSettings reads who must sign in (GET /auth/settings).
func (c *Client) AuthSettings() (*AuthSettings, error) {
	var st AuthSettings
	if err := c.get("/api/v1/auth/settings", &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// SetAuthMode changes who must sign in (PUT /auth/settings).
func (c *Client) SetAuthMode(mode string) (*AuthSettings, error) {
	var st AuthSettings
	if err := c.send(http.MethodPut, "/api/v1/auth/settings", AuthSettings{Mode: mode}, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// AuthAPIKey reads the API key (GET /auth/api-key).
func (c *Client) AuthAPIKey() (string, error) {
	var k AuthAPIKey
	if err := c.get("/api/v1/auth/api-key", &k); err != nil {
		return "", err
	}
	return k.APIKey, nil
}

// RegenerateAPIKey replaces the API key (POST /auth/api-key); the old one stops working.
func (c *Client) RegenerateAPIKey() (string, error) {
	var k AuthAPIKey
	if err := c.send(http.MethodPost, "/api/v1/auth/api-key", nil, &k); err != nil {
		return "", err
	}
	return k.APIKey, nil
}
