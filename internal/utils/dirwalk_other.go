//go:build !darwin || !cgo

package utils

import "os"

func (w *dirWalk) readBulk(*os.File, string, []byte) (dirRead, bool) {
	return dirRead{}, false
}
