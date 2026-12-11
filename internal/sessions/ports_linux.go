//go:build linux

package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	maxListeningPorts = 16
	tcpListenHexState = "0A"
)

// listeningTCPPortsForSession inspects /proc read-only to find up to 16 unique sorted TCP
// ports currently in TCP_LISTEN state owned by rootPID or any descendant process in its
// tree/session (REQ-RMT-010, DD-036).
func listeningTCPPortsForSession(rootPID int) []int {
	if rootPID <= 0 {
		return nil
	}
	pids := collectProcessTreePIDs(rootPID)
	if len(pids) == 0 {
		return nil
	}
	inodes := collectSocketInodes(pids)
	if len(inodes) == 0 {
		return nil
	}

	seen := make(map[int]struct{})
	if raw, err := os.ReadFile("/proc/net/tcp"); err == nil {
		for _, port := range parseProcNetTCPListening(string(raw), inodes) {
			seen[port] = struct{}{}
		}
	}
	if raw, err := os.ReadFile("/proc/net/tcp6"); err == nil {
		for _, port := range parseProcNetTCPListening(string(raw), inodes) {
			seen[port] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	ports := make([]int, 0, len(seen))
	for p := range seen {
		ports = append(ports, p)
	}
	slices.Sort(ports)
	if len(ports) > maxListeningPorts {
		ports = ports[:maxListeningPorts]
	}
	return ports
}

func collectProcessTreePIDs(rootPID int) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return []int{rootPID}
	}
	children := make(map[int][]int)
	inSession := make(map[int]struct{})
	inSession[rootPID] = struct{}{}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		ppid, sid, ok := readProcParentAndSession(pid)
		if !ok {
			continue
		}
		children[ppid] = append(children[ppid], pid)
		if sid == rootPID {
			inSession[pid] = struct{}{}
		}
	}

	visited := make(map[int]struct{}, len(inSession)+4)
	queue := make([]int, 0, len(inSession)+4)
	for pid := range inSession {
		visited[pid] = struct{}{}
		queue = append(queue, pid)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range children[cur] {
			if _, ok := visited[ch]; !ok {
				visited[ch] = struct{}{}
				queue = append(queue, ch)
			}
		}
	}
	out := make([]int, 0, len(visited))
	for pid := range visited {
		out = append(out, pid)
	}
	return out
}

func readProcParentAndSession(pid int) (ppid, sid int, ok bool) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, 0, false
	}
	s := string(raw)
	closeParen := strings.LastIndexByte(s, ')')
	if closeParen < 0 || closeParen+2 >= len(s) {
		return 0, 0, false
	}
	fields := strings.Fields(s[closeParen+2:])
	// fields[0]=state, fields[1]=ppid, fields[2]=pgrp, fields[3]=session
	if len(fields) < 4 {
		return 0, 0, false
	}
	ppid, err1 := strconv.Atoi(fields[1])
	sid, err2 := strconv.Atoi(fields[3])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return ppid, sid, true
}

func collectSocketInodes(pids []int) map[uint64]struct{} {
	inodes := make(map[uint64]struct{})
	for _, pid := range pids {
		fdDir := fmt.Sprintf("/proc/%d/fd", pid)
		entries, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			target, err := os.Readlink(filepath.Join(fdDir, e.Name()))
			if err != nil {
				continue
			}
			if rest, ok := strings.CutPrefix(target, "socket:["); ok && strings.HasSuffix(rest, "]") {
				ino, err := strconv.ParseUint(rest[:len(rest)-1], 10, 64)
				if err == nil && ino > 0 {
					inodes[ino] = struct{}{}
				}
			}
		}
	}
	return inodes
}

// parseProcNetTCPListening parses Linux /proc/net/tcp or /proc/net/tcp6 content and returns
// local TCP ports in TCP_LISTEN (0A) whose inode appears in inodes.
func parseProcNetTCPListening(raw string, inodes map[uint64]struct{}) []int {
	var out []int
	for i, line := range strings.Split(raw, "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		// sl local_address rem_address st tx_queue:rx_queue tr:tm->when retrnsmt uid timeout inode
		if len(fields) < 10 {
			continue
		}
		if !strings.EqualFold(fields[3], tcpListenHexState) {
			continue
		}
		ino, err := strconv.ParseUint(fields[9], 10, 64)
		if err != nil || ino == 0 {
			continue
		}
		if _, ok := inodes[ino]; !ok {
			continue
		}
		_, portHex, ok := strings.Cut(fields[1], ":")
		if !ok {
			continue
		}
		port, err := strconv.ParseUint(portHex, 16, 16)
		if err != nil || port == 0 {
			continue
		}
		out = append(out, int(port))
	}
	return out
}
