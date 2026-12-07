package api

import (
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/taurzon5/Nyaanchiver/src/internal/backup"
)

// ListBackups reads GET /backups (decisions/261).
func (c *Client) ListBackups() (*BackupsResponse, error) {
	var out BackupsResponse
	if err := c.get("/api/v1/backups", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateBackup makes a backup now (POST /backups).
func (c *Client) CreateBackup() (*backup.Info, error) {
	var out backup.Info
	if err := c.sendSlow(http.MethodPost, "/api/v1/backups", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadBackup copies a backup's zip to w (GET /backups/{name}/download).
func (c *Client) DownloadBackup(name string, w io.Writer) error {
	slow := *c.httpClient
	slow.Timeout = slowTimeout
	resp, err := c.doRequestWith(&slow, http.MethodGet, "/api/v1/backups/"+url.PathEscape(name)+"/download", nil)
	if err != nil {
		return err
	}
	if resp.Header.Get("Content-Type") != "application/zip" {
		if err := c.parseResponse(resp, nil); err != nil {
			return err
		}
		return fmt.Errorf("the daemon answered something other than a zip")
	}
	defer resp.Body.Close()
	_, err = io.Copy(w, resp.Body)
	return err
}

// RestoreBackupSettings puts a backup's config.json back while the daemon runs
// (POST /backups/{name}/restore-settings).
func (c *Client) RestoreBackupSettings(name string) (*RestoreSettingsResponse, error) {
	var out RestoreSettingsResponse
	if err := c.sendSlow(http.MethodPost, "/api/v1/backups/"+url.PathEscape(name)+"/restore-settings", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetRecovery reads GET /recovery: whether config.json can't be read, and its backups.
func (c *Client) GetRecovery() (*RecoveryStatus, error) {
	var out RecoveryStatus
	if err := c.get("/api/v1/recovery", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ChooseRecovery ends recovery: restore a backup's settings, or start fresh (POST /recovery).
func (c *Client) ChooseRecovery(action, backupName string) error {
	return c.send(http.MethodPost, "/api/v1/recovery", RecoveryChoice{Action: action, Backup: backupName}, nil)
}
