// SPDX-License-Identifier: GPL-3.0-or-later

package opnsense

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// backupPath downloads the current configuration (System > Configuration > Backups).
const backupPath = "/core/backup/download/this"

// ConfigBackup returns the configuration of the firewall, config.xml (task
// 19.5). It contains secrets: password hashes, keys and pre-shared keys.
func (c *Client) ConfigBackup(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api"+backupPath, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.key, c.secret)
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: GET %s: %w", ErrUnavailable, backupPath, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("%w: GET %s: %w", ErrUnavailable, backupPath, err)
	}
	c.log.Trace().Str("path", backupPath).Int("status", resp.StatusCode).Dur("took", time.Since(start)).Msg("opnsense request")
	switch {
	case len(data) > maxResponse:
		return nil, fmt.Errorf("opnsense: GET %s: response larger than %d bytes", backupPath, maxResponse)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, &Error{Method: http.MethodGet, Path: backupPath, Status: resp.StatusCode, Text: errorText(data)}
	case !bytes.Contains(data[:min(len(data), 512)], []byte("<opnsense>")):
		// An HTML page (for example the login page) is no configuration.
		return nil, fmt.Errorf("%w: GET %s: no OPNsense configuration", ErrUnavailable, backupPath)
	}
	return data, nil
}
