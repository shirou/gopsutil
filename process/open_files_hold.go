// SPDX-License-Identifier: BSD-3-Clause

package process

type openFileLookup int

const (
	openFileNotDisk openFileLookup = iota
	openFileReady
	openFileBlocked
)

// openFileHold reports whether the caller closes this handle before the
// next duplicate, and whether the scan stops.
// GetFinalPathNameByHandle has no cancel. A blocked lookup keeps its
// handle until that call returns, and the scan stops so the next handle
// does not start another lookup. Do not terminate the lookup thread.
func openFileHold(kind openFileLookup) (closeNow, stop bool) {
	switch kind {
	case openFileNotDisk, openFileReady:
		return true, false
	case openFileBlocked:
		return false, true
	default:
		return true, true
	}
}
