package main

// #include <sys/sendfile.h>
import "C"

import (
	"errors"
	"io"
	"os"
	"syscall"
)

// maxSend is the most to request from a single sendfile call. The kernel
// transfers at most 0x7ffff000 bytes per call regardless of the count.
const maxSend = 1 << 30

func copyFile(src, dst string) error {
	sf, err := os.Open(src)
	if err != nil {
		return err
	}
	defer sf.Close()

	st, err := sf.Stat()
	if err != nil {
		return err
	}

	df, err := os.Create(dst)
	if err != nil {
		return err
	}

	err = sendAll(st.Size(), func(count int64) (int64, error) {
		n, err := C.sendfile(C.int(df.Fd()), C.int(sf.Fd()), nil, C.size_t(count))
		if n < 0 {
			return 0, err
		}
		return int64(n), nil
	})

	// Some filesystems only report a failed write on close
	if closeErr := df.Close(); err == nil {
		err = closeErr
	}
	return err
}

// sendAll calls send until size bytes have been transferred. Each call may
// transfer fewer bytes than requested.
func sendAll(size int64, send func(count int64) (int64, error)) error {
	for remaining := size; remaining > 0; {
		n, err := send(min(remaining, maxSend))
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
		remaining -= n
	}
	return nil
}
