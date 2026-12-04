package blockdev

// DeviceInfo is what the safety checks need to know about a block device
// before anything writes it.
type DeviceInfo struct {
	Removable bool
	// Mounted lists mount points of the device or any partition of it.
	Mounted []string
}
