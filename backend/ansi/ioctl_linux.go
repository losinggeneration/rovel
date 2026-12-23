//go:build linux

package ansi

import "golang.org/x/sys/unix"

// ioctl request numbers for reading and writing termios on Linux.
const (
	ioctlReadTermios  = unix.TCGETS
	ioctlWriteTermios = unix.TCSETS
)

// flushInput drops input the terminal has received but nobody has read yet.
func flushInput(fd int) error {
	return unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIFLUSH)
}
