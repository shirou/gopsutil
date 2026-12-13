package common

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTemp(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o600))
	return path
}

func TestReadLineMatchesLastLineWithoutNewline(t *testing.T) {
	path := writeTemp(t, "cpu  1 2 3\nbtime 1765400000")
	line, err := ReadLine(path, "btime")
	require.NoError(t, err)
	assert.Equal(t, "btime 1765400000", line)

	line, err = ReadLine(path, "cpu")
	require.NoError(t, err)
	assert.Equal(t, "cpu  1 2 3\n", line)

	line, err = ReadLine(path, "missing")
	require.NoError(t, err)
	assert.Empty(t, line)
}

func TestReadInts(t *testing.T) {
	for _, tt := range []struct {
		name, contents string
		want           int64
	}{
		{"with newline", "262144\n", 262144},
		{"without newline", "262144", 262144},
		{"above int32", "4294967296\n", 4294967296},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ReadInts(writeTemp(t, tt.contents))
			require.NoError(t, err)
			assert.Equal(t, []int64{tt.want}, got)
		})
	}

	_, err := ReadInts(writeTemp(t, ""))
	require.Error(t, err)
	_, err = ReadInts(writeTemp(t, "abc\n"))
	require.Error(t, err)
}

func TestByteToStringAllNUL(t *testing.T) {
	assert.Empty(t, ByteToString([]byte{0, 0, 0, 0}))
	assert.Empty(t, ByteToString([]byte{}))
	assert.Equal(t, "ABC", ByteToString([]byte{65, 66, 67, 0, 0}))
}
