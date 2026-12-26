// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && amd64

package poll

import (
	"errors"
	"io"
	"runtime"
	"internal/strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// io_uring syscalls on linux/amd64.
const (
	sysIoUringSetup    = 425
	sysIoUringEnter    = 426
	sysIoUringRegister = 427

	ioUringEnterGetEvents = 1

	ioUringRegisterEventfd = 4

	ioUringOffSqes = 0x10000000

	ioUringOpRead  = 22
	ioUringOpWrite = 23
	ioUringOpAsyncCancel = 14
	ioUringOpTimeout = 11
	ioUringAsyncCancelUserdata = 1

	ioUringRingEntries = 256
)

type ioUringSqringOffsets struct {
	head        uint32
	tail        uint32
	ringMask    uint32
	ringEntries uint32
	flags       uint32
	dropped     uint32
	array       uint32
	resv1       uint32
	resv2       uint64
}

type ioUringCqringOffsets struct {
	head        uint32
	tail        uint32
	ringMask    uint32
	ringEntries uint32
	overflow    uint32
	cqes        uint32
	flags       uint32
	resv1       uint32
	resv2       uint64
}

type ioUringParams struct {
	sqEntries    uint32
	cqEntries    uint32
	flags        uint32
	sqThreadCPU  uint32
	sqThreadIdle uint32
	features     uint32
	wqFd         uint32
	resv         [3]uint32
	sqOff        ioUringSqringOffsets
	cqOff        ioUringCqringOffsets
}

type ioUringSQE struct {
	opcode      uint8
	flags       uint8
	ioprio      uint16
	fd          int32
	off         uint64
	addr        uint64
	length      uint32
	opFlags     uint32
	userData    uint64
	bufIndex    uint16
	personality uint16
	spliceFd    int32
	addr3       uint64
	pad2        uint64
}

type ioUringCQE struct {
	userData uint64
	res      int32
	flags    uint32
}

type uringOp struct {
	id   uint64
	fd   int
	n    int
	err  error
	done chan struct{}
}

type uringRing struct {
	fd int

	sqEntries uint32
	sqMask    uint32
	sqHead    *uint32
	sqTail    *uint32
	sqArray   []uint32
	sqes      []ioUringSQE

	cqEntries uint32
	cqMask    uint32
	cqHead    *uint32
	cqTail    *uint32
	cqes      []ioUringCQE

	mu sync.Mutex

	opMu   sync.Mutex
	ops    map[uint64]*uringOp
	nextID uint64

	eventFD    int
	eventPoll  *FD
	eventMem   []byte
	sqRingMem  []byte
	cqRingMem  []byte
	sqesMem    []byte
}

var (
	uringOnce sync.Once
	uringRingInst *uringRing

	uringSubmits    uint64
	uringCompletions uint64
)

// MyOSUringStats reports whether the io_uring backend is available and how
// many operations were submitted/completed so far.
func MyOSUringStats() (bool, uint64, uint64) {
	if getUring() == nil {
		return false, 0, 0
	}
	return true, atomic.LoadUint64(&uringSubmits), atomic.LoadUint64(&uringCompletions)
}

// uringFileCandidate reports whether fd refers to a regular file that can use
// the process-wide io_uring backend. Availability of io_uring itself is checked
// lazily when the first I/O is submitted.
func uringFileCandidate(fd int) bool {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return false
	}
	return st.Mode&syscall.S_IFMT == syscall.S_IFREG
}

func getUring() *uringRing {
	uringOnce.Do(func() {
		uringRingInst = setupUring()
	})
	return uringRingInst
}

func setupUring() *uringRing {
	var params ioUringParams
	fd, _, errno := syscall.Syscall(sysIoUringSetup, ioUringRingEntries, uintptr(unsafe.Pointer(&params)), 0)
	if errno != 0 {
		return nil
	}
	r := &uringRing{fd: int(fd)}
	cleanup := func() {
		if r.sqesMem != nil {
			_ = syscall.Munmap(r.sqesMem)
		}
		if r.cqRingMem != nil {
			_ = syscall.Munmap(r.cqRingMem)
		}
		if r.sqRingMem != nil {
			_ = syscall.Munmap(r.sqRingMem)
		}
		if r.eventFD >= 0 {
			_ = syscall.Close(r.eventFD)
		}
		if r.fd >= 0 {
			_ = syscall.Close(r.fd)
		}
	}
	r.eventFD = -1
	r.fd = int(fd)

	sqRingSize := params.sqOff.array + params.sqEntries*4
	cqRingSize := params.cqOff.cqes + params.cqEntries*16
	sqesSize := params.sqEntries * 64

	var err error
	r.sqRingMem, err = syscall.Mmap(r.fd, 0, int(sqRingSize), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		cleanup()
		return nil
	}
	r.cqRingMem, err = syscall.Mmap(r.fd, 0x8000000, int(cqRingSize), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		cleanup()
		return nil
	}
	r.sqesMem, err = syscall.Mmap(r.fd, ioUringOffSqes, int(sqesSize), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		cleanup()
		return nil
	}

	r.sqEntries = params.sqEntries
	r.sqMask = *(*uint32)(unsafe.Pointer(&r.sqRingMem[params.sqOff.ringMask]))
	r.sqHead = (*uint32)(unsafe.Pointer(&r.sqRingMem[params.sqOff.head]))
	r.sqTail = (*uint32)(unsafe.Pointer(&r.sqRingMem[params.sqOff.tail]))
	r.sqArray = unsafe.Slice((*uint32)(unsafe.Pointer(&r.sqRingMem[params.sqOff.array])), params.sqEntries)
	r.sqes = unsafe.Slice((*ioUringSQE)(unsafe.Pointer(&r.sqesMem[0])), params.sqEntries)

	r.cqEntries = params.cqEntries
	r.cqMask = *(*uint32)(unsafe.Pointer(&r.cqRingMem[params.cqOff.ringMask]))
	r.cqHead = (*uint32)(unsafe.Pointer(&r.cqRingMem[params.cqOff.head]))
	r.cqTail = (*uint32)(unsafe.Pointer(&r.cqRingMem[params.cqOff.tail]))
	r.cqes = unsafe.Slice((*ioUringCQE)(unsafe.Pointer(&r.cqRingMem[params.cqOff.cqes])), params.cqEntries)

	efd, _, errno := syscall.Syscall(syscall.SYS_EVENTFD2, 0, 0x800|0x80000, 0) // EFD_NONBLOCK|EFD_CLOEXEC
	if errno != 0 {
		cleanup()
		return nil
	}
	r.eventFD = int(efd)
	_, _, errno = syscall.Syscall6(sysIoUringRegister, uintptr(r.fd), ioUringRegisterEventfd, uintptr(unsafe.Pointer(&r.eventFD)), 1, 0, 0)
	if errno != 0 {
		cleanup()
		return nil
	}

	ev := &FD{Sysfd: r.eventFD, IsStream: true, ZeroReadIsEOF: false}
	if err := ev.Init("file", true); err != nil {
		cleanup()
		return nil
	}
	r.eventPoll = ev
	r.ops = make(map[uint64]*uringOp)
	go r.completionLoop()
	return r
}

func (r *uringRing) completionLoop() {
	var buf [8]byte
	for {
		_, err := r.eventPoll.Read(buf[:])
		if err != nil {
			if err == syscall.EINTR {
				continue
			}
			return
		}
		r.drainCQ()
	}
}

func (r *uringRing) drainCQ() {
	for {
		head := atomic.LoadUint32(r.cqHead)
		tail := atomic.LoadUint32(r.cqTail)
		if head == tail {
			return
		}
		for head != tail {
			cqe := &r.cqes[head&r.cqMask]
			id := cqe.userData
			res := cqe.res
			head++
			r.complete(id, res)
		}
		atomic.StoreUint32(r.cqHead, head)
	}
}

func (r *uringRing) complete(id uint64, res int32) {
	r.opMu.Lock()
	op := r.ops[id]
	if op != nil {
		delete(r.ops, id)
	}
	r.opMu.Unlock()
	if op == nil {
		return
	}
	if res < 0 {
		op.err = syscall.Errno(-res)
	} else {
		op.n = int(res)
	}
	atomic.AddUint64(&uringCompletions, 1)
	close(op.done)
}

func (r *uringRing) enter(toSubmit uint32) error {
	for {
		_, _, errno := syscall.Syscall6(sysIoUringEnter, uintptr(r.fd), uintptr(toSubmit), 0, 0, 0, 0)
		if errno == syscall.EINTR {
			continue
		}
		if errno != 0 {
			return errno
		}
		return nil
	}
}

func (r *uringRing) enqueue(opcode uint8, fd int, addr uint64, length uint32, off uint64, opFlags uint32, sqeFlags uint8, userData uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for {
		tail := atomic.LoadUint32(r.sqTail)
		head := atomic.LoadUint32(r.sqHead)
		if tail-head < r.sqEntries {
			break
		}
		if err := r.enter(tail - head); err != nil {
			return err
		}
		runtime.Gosched()
	}
	tail := atomic.LoadUint32(r.sqTail)
	idx := tail & r.sqMask
	sqe := &r.sqes[idx]
	*sqe = ioUringSQE{}
	sqe.opcode = opcode
	sqe.flags = sqeFlags
	sqe.fd = int32(fd)
	sqe.off = off
	sqe.addr = addr
	sqe.length = length
	sqe.opFlags = opFlags
	sqe.userData = userData
	r.sqArray[idx] = idx
	atomic.StoreUint32(r.sqTail, tail+1)
	return r.enter(1)
}

func (r *uringRing) submit(opcode uint8, fd int, buf unsafe.Pointer, length int, off int64) (*uringOp, error) {
	id := atomic.AddUint64(&r.nextID, 1)
	op := &uringOp{id: id, fd: fd, done: make(chan struct{})}
	r.opMu.Lock()
	r.ops[id] = op
	r.opMu.Unlock()
	if err := r.enqueue(opcode, fd, uint64(uintptr(buf)), uint32(length), uint64(off), 0, 0, id); err != nil {
		r.removeOp(id)
		return nil, err
	}
	atomic.AddUint64(&uringSubmits, 1)
	return op, nil
}

func (r *uringRing) submitCancel(id uint64) {
	_ = r.enqueue(ioUringOpAsyncCancel, -1, id, 0, 0, ioUringAsyncCancelUserdata, 0, 0)
}

type kernelTimespec struct {
	sec  int64
	nsec int64
}

// MyOSUringCancelSelfTest submits a long timeout op and cancels it with
// IORING_OP_ASYNC_CANCEL. It returns false,nil when io_uring is unavailable.
func MyOSUringCancelSelfTest() (bool, error) {
	r := getUring()
	if r == nil {
		return false, nil
	}
	ts := &kernelTimespec{sec: 5}
	id := atomic.AddUint64(&r.nextID, 1)
	op := &uringOp{id: id, done: make(chan struct{})}
	r.opMu.Lock()
	r.ops[id] = op
	r.opMu.Unlock()
	if err := r.enqueue(ioUringOpTimeout, -1, uint64(uintptr(unsafe.Pointer(ts))), 1, 0, 0, 0, id); err != nil {
		r.removeOp(id)
		return false, err
	}
	r.submitCancel(id)
	<-op.done
	if op.err == syscall.ECANCELED {
		return true, nil
	}
	if op.err == nil {
		return false, errors.New("timeout completed before cancel")
	}
	return false, op.err
}

// MyOSUringReadCancelSelfTest submits a pending pipe read and cancels it.
// It validates the read-op cancellation path, not just timeout cancellation.
func MyOSUringReadCancelSelfTest() (bool, error) {
	r := getUring()
	if r == nil {
		return false, nil
	}
	var pfd [2]int
	if err := syscall.Pipe(pfd[:]); err != nil {
		return false, err
	}
	defer syscall.Close(pfd[0])
	defer syscall.Close(pfd[1])
	buf, ptr, err := uringAlloc(1)
	if err != nil {
		return false, err
	}
	defer syscall.Munmap(buf)
	id := atomic.AddUint64(&r.nextID, 1)
	op := &uringOp{id: id, fd: pfd[0], done: make(chan struct{})}
	r.opMu.Lock()
	r.ops[id] = op
	r.opMu.Unlock()
	if err := r.enqueue(ioUringOpRead, pfd[0], uint64(uintptr(ptr)), 1, 0, 0, 0, id); err != nil {
		r.removeOp(id)
		return false, err
	}
	r.submitCancel(id)
	<-op.done
	if op.err == syscall.ECANCELED {
		return true, nil
	}
	if op.err == nil {
		return false, errors.New("pipe read completed before cancel")
	}
	return false, op.err
}

// MyOSUringFileCancelSelfTest creates a large regular file in the current
// directory, opens it with O_DIRECT, submits a pending read with IOSQE_ASYNC,
// cancels it, and checks ECANCELED. It returns false,nil when io_uring or
// O_DIRECT is unavailable.
func MyOSUringFileCancelSelfTest() (bool, error) {
	r := getUring()
	if r == nil {
		return false, nil
	}
	for _, size := range []int{64 << 20, 256 << 20} {
		path := "myos-uring-file-cancel-" + strconv.Itoa(syscall.Getpid()) + "-" + strconv.Itoa(size)
		fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_CREAT|syscall.O_TRUNC, 0600)
		if err != nil {
			return false, err
		}
		chunk := make([]byte, 1<<20)
		ok := true
		for off := 0; off < size; {
			n, werr := syscall.Write(fd, chunk)
			if werr != nil {
				ok = false
				err = werr
				break
			}
			if n <= 0 {
				ok = false
				err = errors.New("short write")
				break
			}
			off += n
		}
		if ok {
			err = syscall.Fsync(fd)
		}
		syscall.Close(fd)
		if !ok || err != nil {
			syscall.Unlink(path)
			return false, err
		}
		fd, err = syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECT, 0)
		if err != nil {
			syscall.Unlink(path)
			if err == syscall.EINVAL || err == syscall.EOPNOTSUPP {
				return false, nil
			}
			return false, err
		}
		buf, ptr, err := uringAlloc(size)
		if err != nil {
			syscall.Close(fd)
			syscall.Unlink(path)
			return false, err
		}
		id := atomic.AddUint64(&r.nextID, 1)
		op := &uringOp{id: id, fd: fd, done: make(chan struct{})}
		r.opMu.Lock()
		r.ops[id] = op
		r.opMu.Unlock()
		// IOSQE_ASYNC forces the read through io-wq so it is pending when the
		// cancel request is processed.
		err = r.enqueue(ioUringOpRead, fd, uint64(uintptr(ptr)), uint32(size), 0, 0, 1<<4, id)
		if err != nil {
			r.removeOp(id)
			syscall.Close(fd)
			syscall.Munmap(buf)
			syscall.Unlink(path)
			return false, err
		}
		r.submitCancel(id)
		<-op.done
		syscall.Close(fd)
		syscall.Munmap(buf)
		syscall.Unlink(path)
		if op.err == syscall.ECANCELED {
			return true, nil
		}
		if op.err == nil {
			continue
		}
		return false, op.err
	}
	return false, errors.New("regular file read completed before cancel")
}

func cancelUringOps(fd int) {
	r := uringRingInst
	if r == nil {
		return
	}
	var ids []uint64
	r.opMu.Lock()
	for id, op := range r.ops {
		if op.fd == fd {
			ids = append(ids, id)
		}
	}
	r.opMu.Unlock()
	for _, id := range ids {
		r.submitCancel(id)
	}
}

func (r *uringRing) removeOp(id uint64) {
	r.opMu.Lock()
	delete(r.ops, id)
	r.opMu.Unlock()
}

func uringAlloc(n int) ([]byte, unsafe.Pointer, error) {
	if n <= 0 {
		return nil, nil, nil
	}
	b, err := syscall.Mmap(-1, 0, n, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANONYMOUS)
	if err != nil {
		return nil, nil, err
	}
	return b, unsafe.Pointer(&b[0]), nil
}

func (fd *FD) uringRead(p []byte, off int64) (int, error, bool) {
	r := getUring()
	if r == nil {
		return 0, nil, false
	}
	if len(p) == 0 {
		return 0, nil, true
	}
	buf, ptr, err := uringAlloc(len(p))
	if err != nil {
		return 0, nil, false
	}
	defer syscall.Munmap(buf)
	op, err := r.submit(ioUringOpRead, fd.Sysfd, ptr, len(p), off)
	if err != nil {
		return 0, nil, false
	}
	<-op.done
	n, err := op.n, op.err
	if err != nil {
		return 0, err, true
	}
	if n > len(p) {
		n = len(p)
	}
	copy(p, buf[:n])
	return n, nil, true
}

func (fd *FD) uringWrite(p []byte, off int64) (int, error, bool) {
	r := getUring()
	if r == nil {
		return 0, nil, false
	}
	total := 0
	for len(p) > 0 {
		chunk := p
		if len(chunk) > maxRW {
			chunk = chunk[:maxRW]
		}
		buf, ptr, err := uringAlloc(len(chunk))
		if err != nil {
			return total, err, total > 0
		}
		copy(buf, chunk)
		op, err := r.submit(ioUringOpWrite, fd.Sysfd, ptr, len(chunk), off)
		if err != nil {
			_ = syscall.Munmap(buf)
			if total > 0 {
				return total, err, true
			}
			return 0, nil, false
		}
		<-op.done
		n, err := op.n, op.err
		_ = syscall.Munmap(buf)
		if n > 0 {
			total += n
			p = p[n:]
			if off >= 0 {
				off += int64(n)
			}
		}
		if err != nil {
			return total, err, true
		}
		if n == 0 {
			return total, io.ErrUnexpectedEOF, true
		}
	}
	return total, nil, true
}
