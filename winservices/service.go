// SPDX-License-Identifier: BSD-3-Clause

package winservices

import "errors"

// ErrServiceNotOpen is returned by query methods when NewService has not
// opened the service handle. ListServices returns values in that state.
var ErrServiceNotOpen = errors.New("service handle is not open")

func requireOpen(opened bool) error {
	if !opened {
		return ErrServiceNotOpen
	}
	return nil
}

func releaseOpen(opened bool, release func() error) error {
	if !opened || release == nil {
		return nil
	}
	return release()
}
