// SPDX-License-Identifier: GPL-3.0-or-later

package dhcp

import "time"

// SetDuplicateWait shortens the wait after a duplicate report in tests.
func (s *Service) SetDuplicateWait(d time.Duration) { s.duplicateWait = d }
