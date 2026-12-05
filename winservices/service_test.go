// SPDX-License-Identifier: BSD-3-Clause

package winservices

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRequireOpen(t *testing.T) {
	require.ErrorIs(t, requireOpen(false), ErrServiceNotOpen)
	require.NoError(t, requireOpen(true))
}

func TestReleaseOpen(t *testing.T) {
	called := false
	err := releaseOpen(false, func() error {
		called = true
		return errors.New("closed")
	})
	require.NoError(t, err)
	require.False(t, called)

	err = releaseOpen(true, func() error {
		called = true
		return nil
	})
	require.NoError(t, err)
	require.True(t, called)

	err = releaseOpen(true, func() error {
		return errors.New("close failed")
	})
	require.EqualError(t, err, "close failed")

	require.NoError(t, releaseOpen(true, nil))
}
