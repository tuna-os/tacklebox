//go:build !linux

package blockdev

import "errors"

// Inspect is only implemented on Linux.
func Inspect(string) (DeviceInfo, error) {
	return DeviceInfo{}, errors.New("block device inspection is only implemented on Linux")
}
