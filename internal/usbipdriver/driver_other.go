//go:build !windows

package usbipdriver

// IsInstalled reports whether USBIP driver support is available (Windows-only).
func IsInstalled() (bool, string, error) {
	return false, "", ErrUnsupported
}

// Install is only supported on Windows.
func Install(Options) error {
	return ErrUnsupported
}
