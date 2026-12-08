// SPDX-License-Identifier: GPL-3.0-or-later

package aoscx

import (
	"context"
	"errors"
	"net/http"
	"reflect"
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
// Both are compared as JSON documents, so the order of keys does not matter.
func (c *Client) ConfigUnsaved(ctx context.Context) (bool, error) {
	var running, startup any
	if err := c.Get(ctx, "/fullconfigs/running-config", &running); err != nil {
		return false, err
	}
	if err := c.Get(ctx, "/fullconfigs/startup-config", &startup); err != nil {
		return false, err
	}
	return !reflect.DeepEqual(running, startup), nil
}
