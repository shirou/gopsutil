// SPDX-License-Identifier: BSD-3-Clause
//go:build windows

package winservices

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestListedServiceQueriesReturnNotOpen(t *testing.T) {
	s := &Service{Name: "Spooler"}

	_, err := s.QueryStatus()
	require.ErrorIs(t, err, ErrServiceNotOpen)

	_, err = s.QueryServiceConfig()
	require.ErrorIs(t, err, ErrServiceNotOpen)

	require.ErrorIs(t, s.GetServiceDetail(), ErrServiceNotOpen)
	require.NoError(t, s.Close())
	require.NoError(t, s.Close())
}

func TestNilServiceQueriesReturnNotOpen(t *testing.T) {
	var s *Service

	_, err := s.QueryStatus()
	require.ErrorIs(t, err, ErrServiceNotOpen)

	_, err = s.QueryServiceConfig()
	require.ErrorIs(t, err, ErrServiceNotOpen)

	require.ErrorIs(t, s.GetServiceDetail(), ErrServiceNotOpen)
	require.NoError(t, s.Close())
}
