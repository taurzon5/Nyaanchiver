package api

import (
	"net/url"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/diagnostics"
)

// LogFiles lists the daemon's log files: daemon.log, then the rotated ones, newest first
// (GET /logs/files).
func (c *Client) LogFiles() ([]diagnostics.LogFile, error) {
	var out []diagnostics.LogFile
	if err := c.get("/api/v1/logs/files", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Logs returns the last lines of daemon.log, or of the log file named by file, oldest first
// (GET /logs).
func (c *Client) Logs(lines int, file string) ([]string, error) {
	q := url.Values{}
	if lines > 0 {
		q.Set("lines", strconv.Itoa(lines))
	}
	if file != "" {
		q.Set("file", file)
	}
	path := "/api/v1/logs"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out LogsResponse
	if err := c.get(path, &out); err != nil {
		return nil, err
	}
	return out.Lines, nil
}
