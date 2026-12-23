package sandbox

import (
	"bytes"
	"encoding/binary"
	"runtime"

	"golang.org/x/sys/unix"
)

// Namespaces do not cover everything, so a filter closes the rest:
//
//   - The kernel keyrings. A process with the same user id can find the login
//     session's keys in /proc/keys and read them.
//   - Socket families that no network namespace separates. AF_VSOCK talks to
//     the host of a virtual machine. Only Unix, IP and netlink stay.
//   - io_uring, which opens sockets without the system call the filter sees.
//
// A refused call fails as if the kernel lacked the feature.

// callTable has the numbers of one system call table a process on this machine
// can use. A number of 0 marks a call the table does not have.
type callTable struct {
	arch         uint32
	missing      []uint32 // ENOSYS: add_key, request_key, keyctl, io_uring_setup
	socket, pair uint32
	// multiplexed is socketcall, whose arguments a filter cannot read. A C
	// library that finds it missing uses the direct calls.
	multiplexed uint32
}

var callTables = map[string][]callTable{
	"amd64": {
		{unix.AUDIT_ARCH_X86_64, []uint32{248, 249, 250, 425}, 41, 53, 0},
		{unix.AUDIT_ARCH_I386, []uint32{286, 287, 288, 425}, 359, 360, 102},
	},
	"arm64": {
		{unix.AUDIT_ARCH_AARCH64, []uint32{217, 218, 219, 425}, 198, 199, 0},
		{unix.AUDIT_ARCH_ARM, []uint32{309, 310, 311, 425}, 281, 288, 102},
	},
}

// x32Bit marks the third amd64 table (x32), which reuses the numbers.
const x32Bit = 0x40000000

var allowedFamilies = []uint32{unix.AF_UNIX, unix.AF_INET, unix.AF_INET6, unix.AF_NETLINK}

// callFilter returns the BPF program, or nil for an unknown processor.
func callFilter() []byte {
	tables, ok := callTables[runtime.GOARCH]
	if !ok {
		return nil
	}
	const (
		load = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
		jeq  = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
		and  = unix.BPF_ALU | unix.BPF_AND | unix.BPF_K
		ret  = unix.BPF_RET | unix.BPF_K
		// Offsets in struct seccomp_data. The first argument's low half is
		// enough: both processors are little endian and the kernel takes an int.
		offNr, offArch, offArg0 = 0, 4, 16
		allow                   = unix.SECCOMP_RET_ALLOW
		noCall                  = unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS)
		noFamily                = unix.SECCOMP_RET_ERRNO | uint32(unix.EAFNOSUPPORT)
	)
	var prog []unix.SockFilter
	add := func(code uint16, k uint32, jt, jf int) {
		prog = append(prog, unix.SockFilter{Code: code, K: k, Jt: uint8(jt), Jf: uint8(jf)})
	}
	for _, t := range tables {
		missing := t.missing
		if t.multiplexed != 0 {
			missing = append(append([]uint32(nil), missing...), t.multiplexed)
		}
		m, f := len(missing), len(allowedFamilies)
		// The block below: 2 loads, m+2 tests, allow, refuse, 1 load, f tests,
		// refuse, allow.
		add(load, offArch, 0, 0)
		add(jeq, t.arch, 0, 2+m+2+2+1+f+2)
		add(load, offNr, 0, 0)
		add(and, ^uint32(x32Bit), 0, 0)
		for i, nr := range missing {
			add(jeq, nr, m-1-i+2+1, 0)
		}
		add(jeq, t.socket, 3, 0)
		add(jeq, t.pair, 2, 0)
		add(ret, allow, 0, 0)
		add(ret, noCall, 0, 0)
		add(load, offArg0, 0, 0)
		for i, family := range allowedFamilies {
			add(jeq, family, f-1-i+1, 0)
		}
		add(ret, noFamily, 0, 0)
		add(ret, allow, 0, 0)
	}
	// Any other table is unknown here, so nothing of it runs.
	add(ret, noCall, 0, 0)
	var b bytes.Buffer
	_ = binary.Write(&b, binary.NativeEndian, prog)
	return b.Bytes()
}
