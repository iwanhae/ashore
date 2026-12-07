//go:build !darwin

package autostart

// Enable is only supported on macOS.
func Enable(_, _ string) error {
	return ErrUnsupported
}

// Disable is only supported on macOS.
func Disable() error {
	return ErrUnsupported
}

// Enable is only supported on macOS.
func (m *Manager) Enable(_, _ string) error {
	return ErrUnsupported
}

// Disable is only supported on macOS.
func (m *Manager) Disable() error {
	return ErrUnsupported
}
