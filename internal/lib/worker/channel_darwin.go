package worker

import (
	"net"
	"os"
	"sync"
	"syscall"
	"time"
)

// The standalone adapter maps its private launch socket to descriptor 2. Move it out
// of stderr before any logging. Never accept a path or fall back to exec.
func Connect() error {
	fd, err := syscall.Dup(2)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), "workers")
	defer f.Close()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer null.Close()
	if err = syscall.Dup2(int(null.Fd()), 2); err != nil {
		return err
	}
	c, err := net.FileConn(f)
	if err != nil {
		return err
	}
	channel, ok := c.(*net.UnixConn)
	if !ok {
		c.Close()
		return errChannel
	}
	Open = NewLauncher(channel)
	return nil
}

func NewLauncher(channel *net.UnixConn) Launcher {
	var mu sync.Mutex
	return func(kind Kind) (*Pipes, error) {
		mu.Lock()
		defer mu.Unlock()
		p, err := launch(channel, kind)
		if err != nil {
			channel.Close()
		}
		return p, err
	}
}

func launch(channel *net.UnixConn, kind Kind) (*Pipes, error) {
	if err := channel.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return nil, err
	}
	if _, err := channel.Write([]byte{byte(kind)}); err != nil {
		return nil, err
	}

	want := 3
	if kind == Renderer {
		want++
	}
	files, err := ReceiveFiles(channel, want)
	if err != nil {
		return nil, err
	}
	p := NewPipes(files[0], files[1], files[2])
	if kind == Renderer {
		p.Diagnostics = files[3]
	}
	return p, nil
}

// ReceiveFiles accepts one version-1 descriptor record from a trusted launcher.
func ReceiveFiles(channel *net.UnixConn, want int) ([]*os.File, error) {
	var ok [1]byte
	control := make([]byte, syscall.CmsgSpace(4*4))
	n, size, flags, _, err := channel.ReadMsgUnix(ok[:], control)
	if err != nil {
		return nil, err
	}
	messages, err := syscall.ParseSocketControlMessage(control[:size])
	if err != nil {
		return nil, err
	}
	var files []*os.File
	var setupErr error
	for i := range messages {
		rights, err := syscall.ParseUnixRights(&messages[i])
		if err != nil {
			break
		}
		for _, fd := range rights {
			syscall.CloseOnExec(fd)
			// Register received endpoints with the poller so Close interrupts I/O.
			if err := syscall.SetNonblock(fd, true); err != nil {
				setupErr = err
			}
			files = append(files, os.NewFile(uintptr(fd), "worker"))
		}
	}
	if setupErr != nil || flags&syscall.MSG_CTRUNC != 0 || n != 1 || ok[0] != 1 || len(files) != want || len(messages) != 1 {
		for _, file := range files {
			file.Close()
		}
		return nil, errChannel
	}
	return files, nil
}
