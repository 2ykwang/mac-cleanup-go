//go:build !darwin

package utils

import "errors"

func listProcessNames() ([]string, error) {
	return nil, errors.New("process list needs macOS")
}
