// SPDX-License-Identifier: GPL-3.0-or-later

package aoscx

import (
	"bytes"
	"context"
	"errors"
	"net/http"
)

// RunningConfig returns the running configuration in CLI format, as "show
// running-config" prints it (task 19.4). It contains secrets in encrypted or
// hashed form.
func (c *Client) RunningConfig(ctx context.Context) ([]byte, error) {
	rep, err := c.request(ctx, http.MethodGet, "/configs/running-config", nil, "text/plain")
	if err != nil {
		return nil, err
	}
	if len(rep.data) == 0 {
		return nil, errors.New("aoscx: the running configuration is empty")
	}
	return rep.data, nil
}

// ConfigUnsaved reports whether the running configuration differs from the
// startup configuration, that is whether "write memory" is due (task 21.2).
// It compares both in CLI format: the JSON forms (/fullconfigs) differ even
// right after a save (firmware 10.08 adds a default QoS DSCP map entry to the
// startup configuration). The switch takes seconds to render them.
func (c *Client) ConfigUnsaved(ctx context.Context) (bool, error) {
	running, err := c.request(ctx, http.MethodGet, "/configs/running-config", nil, "text/plain")
	if err != nil {
		return false, err
	}
	startup, err := c.request(ctx, http.MethodGet, "/configs/startup-config", nil, "text/plain")
	if err != nil {
		return false, err
	}
	return !bytes.Equal(running.data, startup.data), nil
}
