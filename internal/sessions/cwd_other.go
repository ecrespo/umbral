//go:build !linux && !darwin

package sessions

// processCWD is a safe no-op on Windows and other targets where OSC 7 / OSC 9;9 remains authoritative.
func processCWD(int) (string, bool) {
	return "", false
}
