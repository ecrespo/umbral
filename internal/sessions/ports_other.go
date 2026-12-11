//go:build !linux

package sessions

// listeningTCPPortsForSession is a safe no-op on non-Linux hosts until native socket-table
// inspection is enabled there (REQ-RMT-010, DD-036).
func listeningTCPPortsForSession(_ int) []int {
	return nil
}
