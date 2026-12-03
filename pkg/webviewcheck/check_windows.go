//go:build windows

package webviewcheck

// Check dispatches to the current platform's detector.
func Check() Result {
	return CheckWindows()
}
