//go:build !linux

package blockdev

import "errors"

// SysDisk is only implemented on Linux.
func SysDisk(string) (string, error) {
	return "", errors.New("block device inspection is only implemented on Linux")
}

// Inspect is only implemented on Linux.
func Inspect(string) (DeviceInfo, error) {
	return DeviceInfo{}, errors.New("block device inspection is only implemented on Linux")
}
