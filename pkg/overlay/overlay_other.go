//go:build !windows

package overlay

func newPlatformOverlay() (Window, error) {
	return nil, nil
}
