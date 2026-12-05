package sessions

import (
	"bytes"
	"os"
	"strconv"
)

// liveSessionIDs reads /proc in one pass: sids is the set of POSIX session ids that hold a live
// process other than their leader, and pids the live processes. A thread's exited shell still
// counts as an agent's while its session holds one (REQ-ORC-004, T-HRD-36). Its pid cannot be
// reused meanwhile: the kernel keeps a session id allocated while any process is in that
// session. Once the session has emptied it can, so a pid found live again is another process's
// and the shell's session is over. A zombie is not counted, since it cannot connect. ok is false
// when /proc cannot be read, and the caller then fails closed.
func liveSessionIDs() (sids, pids map[int]bool, ok bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, nil, false
	}
	sids, pids = map[int]bool{}, map[int]bool{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue // exited since the listing
		}
		// After the command's closing parenthesis come state, ppid, pgrp and session.
		i := bytes.LastIndexByte(stat, ')')
		if i < 0 {
			continue
		}
		fields := bytes.Fields(stat[i+1:])
		if len(fields) < 4 || string(fields[0]) == "Z" {
			continue
		}
		pids[pid] = true
		if sid, err := strconv.Atoi(string(fields[3])); err == nil && sid != pid {
			sids[sid] = true
		}
	}
	return sids, pids, true
}
