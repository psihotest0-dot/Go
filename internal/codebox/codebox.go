// Package codebox is the closed place the programs Lili writes are tried in (P194, 2026-12-25): a new
// container for every run, without network, without any folder of this computer, not root, read only but for
// two small temporary folders, with little memory and time. The files go in as an archive on its input and only
// its output comes out.
//
// Code a model wrote is never run outside of it: when it cannot be started, the program is not tried, and the
// person is told so.
package codebox

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"go-monolith/internal/program"
)

const (
	// Image is built from services/programs: Python with tkinter and a screen nobody sees. A run neither
	// builds nor downloads it (--pull never).
	Image = "lili-programs:1"
	// maxOutput is how much of the end of the output comes back.
	maxOutput = 16000
	// startRoom is the time the container itself may take, over the time of the command.
	startRoom = 25 * time.Second
	nobody    = 65534
)

// Box runs commands over files; the zero value is ready.
type Box struct{}

// Ready tells whether a run can be started: Docker answers and has the image.
func (Box) Ready(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "docker", "image", "inspect", "--format", "{{.Id}}", Image).Run() == nil
}

// Run runs a shell command over the files and returns the end of what it printed. A command that failed or
// was stopped after limit is no error: its output says so. An error is a place that did not start.
func (Box) Run(ctx context.Context, files []program.File, command string, limit time.Duration) (string, error) {
	pack, err := archive(files)
	if err != nil {
		return "", err
	}
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("codebox: no random name: %w", err)
	}
	name := "lili-box-" + hex.EncodeToString(raw[:])
	runCtx, cancel := context.WithTimeout(ctx, limit+startRoom)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "docker", arguments(name, command, limit)...) //nolint:gosec // G204: the program is the constant docker and the arguments are those of arguments(); the files go on the input
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdin = bytes.NewReader(pack)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	if err == nil {
		return strings.ToValidUTF8(out.String(), "?"), nil
	}
	if runCtx.Err() != nil {
		// Only the client was stopped; the container is stopped by its name.
		killCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stop()
		_ = exec.CommandContext(killCtx, "docker", "kill", name).Run() //nolint:gosec // G204: the name is made above
		return "", errors.Join(errors.New("codebox: the container did not end in time"), ctx.Err())
	}
	return "", fmt.Errorf("codebox: the container did not start: %w: %s", err, strings.TrimSpace(errs.String()))
}

// arguments are those of docker: what makes the place closed is here, and a test names every one of them.
func arguments(name, command string, limit time.Duration) []string {
	id := strconv.Itoa(nobody)
	return []string{"run", "--rm", "-i", "--pull", "never", "--name", name,
		"--network", "none",
		"--read-only", "--tmpfs", "/work:rw,noexec,nosuid,size=32m,mode=1777",
		"--tmpfs", "/tmp:rw,noexec,nosuid,size=8m,mode=1777", // for the screen
		"--user", id + ":" + id, "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--memory", "256m", "--memory-swap", "256m", "--cpus", "1", "--pids-limit", "64",
		"--workdir", "/work", "-e", "HOME=/work", "-e", "TMPDIR=/work", "-e", "PYTHONDONTWRITEBYTECODE=1",
		Image, "sh", "-c",
		`tar -xf - -C /work && timeout -k 1 "$1" sh -c "$2" 2>&1 | tail -c "$3"`,
		"sh", strconv.Itoa(int(limit.Seconds())), command, strconv.Itoa(maxOutput)}
}

// badName: a name that leads out of the folder; one in a folder below it does not. A file the person attached has
// a name of their own ("моят код.py"), not one a program of Lili may have (program.GoodName).
func badName(name string) bool {
	return name == "." || !fs.ValidPath(name) || len(name) > 255 || strings.ContainsAny(name, "\\\x00")
}

// archive packs the files as nobody's.
func archive(files []program.File) ([]byte, error) {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range files {
		if badName(f.Name) {
			return nil, fmt.Errorf("codebox: a file may not be named %q", f.Name)
		}
		if err := w.WriteHeader(&tar.Header{Name: f.Name, Mode: 0o644, Size: int64(len(f.Text)), Uid: nobody, Gid: nobody}); err != nil {
			return nil, fmt.Errorf("codebox: %w", err)
		}
		if _, err := w.Write([]byte(f.Text)); err != nil {
			return nil, fmt.Errorf("codebox: %w", err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("codebox: %w", err)
	}
	return b.Bytes(), nil
}
