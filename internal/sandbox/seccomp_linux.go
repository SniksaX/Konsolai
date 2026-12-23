package sandbox

import (
	"bytes"
	"encoding/binary"
	"runtime"

	"golang.org/x/sys/unix"
)

// The kernel keyrings are not covered by namespaces: a process with the same
// user id can find the login session's keys in /proc/keys and read them. The
// filter makes the three key system calls fail as if the kernel lacked them.

// keyCalls lists add_key, request_key and keyctl per system call table a
// process on this machine can use.
var keyCalls = map[string]map[uint32][3]uint32{
	"amd64": {unix.AUDIT_ARCH_X86_64: {248, 249, 250}, unix.AUDIT_ARCH_I386: {286, 287, 288}},
	"arm64": {unix.AUDIT_ARCH_AARCH64: {217, 218, 219}, unix.AUDIT_ARCH_ARM: {309, 310, 311}},
}

// x32Bit marks the third amd64 table (x32), which reuses the numbers.
const x32Bit = 0x40000000

// keyringFilter returns the BPF program, or nil for an unknown processor.
func keyringFilter() []byte {
	tables, ok := keyCalls[runtime.GOARCH]
	if !ok {
		return nil
	}
	const (
		load = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
		jeq  = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
		and  = unix.BPF_ALU | unix.BPF_AND | unix.BPF_K
		ret  = unix.BPF_RET | unix.BPF_K
		// Offsets in struct seccomp_data.
		offNr, offArch = 0, 4
	)
	refuse := uint32(unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS))
	var prog []unix.SockFilter
	for arch, calls := range tables {
		prog = append(prog,
			unix.SockFilter{Code: load, K: offArch},
			unix.SockFilter{Code: jeq, K: arch, Jf: 7},
			unix.SockFilter{Code: load, K: offNr},
			unix.SockFilter{Code: and, K: ^uint32(x32Bit)},
			unix.SockFilter{Code: jeq, K: calls[0], Jt: 3},
			unix.SockFilter{Code: jeq, K: calls[1], Jt: 2},
			unix.SockFilter{Code: jeq, K: calls[2], Jt: 1},
			unix.SockFilter{Code: ret, K: unix.SECCOMP_RET_ALLOW},
			unix.SockFilter{Code: ret, K: refuse},
		)
	}
	// Any other table is unknown here, so nothing of it runs.
	prog = append(prog, unix.SockFilter{Code: ret, K: refuse})
	var b bytes.Buffer
	_ = binary.Write(&b, binary.NativeEndian, prog)
	return b.Bytes()
}
