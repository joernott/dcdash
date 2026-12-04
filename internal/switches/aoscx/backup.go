// SPDX-License-Identifier: GPL-3.0-or-later

package aoscx

import (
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
