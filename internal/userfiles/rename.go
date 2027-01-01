package userfiles

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"syscall"
	"time"
)

// renameWaits are the pauses between the tries of rename, about 1.3 s together.
var renameWaits = []time.Duration{10, 20, 40, 80, 160, 320, 640} // milliseconds

// rename is root.Rename that waits for whoever looks into the new files. Windows refuses to rename a folder while any
// program has a file of it open ("Access is denied"), and the antivirus and the search of Windows open what was just
// written: a program that was ready could not be kept (seen once in four runs of the tests, 2027-01-01).
func rename(root *os.Root, from, to string) error {
	err := root.Rename(from, to)
	for _, wait := range renameWaits {
		if err == nil || !isHeld(err) {
			return err
		}
		time.Sleep(wait * time.Millisecond)
		err = root.Rename(from, to)
	}
	return err
}

// isHeld: Windows refused because somebody has the file, or a file of the folder, open. It says the same when there is
// no right to it, which waiting does not change.
func isHeld(err error) bool {
	const sharingViolation = syscall.Errno(32)
	return runtime.GOOS == "windows" && (errors.Is(err, fs.ErrPermission) || errors.Is(err, sharingViolation))
}
