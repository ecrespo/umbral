//go:build !linux

package sessions

// liveSessionIDs reads no session membership outside Linux, and answers that no session holds
// a process. Only macOS reaches it — Windows asks the shell's Job Object through TreeOpen first —
// so there an exited shell's survivors are not known as an agent's, a residual of T-HRD-36:
// listing the shell until close would let its reaped pid, once reused, mark a user's process.
func liveSessionIDs() (sids, pids map[int]bool, ok bool) { return map[int]bool{}, map[int]bool{}, true }
