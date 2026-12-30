package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"time"
)

const timeoutExit = 124

// scriptsTimedOut is the detail of a test whose scripts met their own limit.
const scriptsTimedOut = "scripts timed out"

// patience multiplies the time limits of a test. A second try has more.
var patience = 1

const secondPatience = 4

func timeoutResult(name string) *result {
	return &result{Path: name, Outcome: broken, Detail: "timeout"}
}

func (r *result) timedOut() bool {
	return r != nil && r.Outcome == broken && (r.Detail == "timeout" || r.Detail == scriptsTimedOut)
}

// Layout cannot be cancelled. Give context-aware work (including else-js)
// time to shut down, then end this worker if the page still hasn't returned.
func (r *runner) serve() error {
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var name string
		if err := in.Decode(&name); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if !fs.ValidPath(name) {
			return fmt.Errorf("invalid test path %q", name)
		}
		watchdog := time.AfterFunc(r.timeout+250*time.Millisecond, func() { os.Exit(timeoutExit) })
		res := r.run(name)
		if !watchdog.Stop() {
			os.Exit(timeoutExit)
		}
		if err := out.Encode(res); err != nil {
			return err
		}
	}
}

// Each slot keeps one process warm. Reap a failed worker before starting
// its replacement so timeouts cannot increase the number of active tests.
type process struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	send    *json.Encoder
	receive *json.Decoder
}

func (p *process) start(cmd *exec.Cmd) error {
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	*p = process{cmd, in, json.NewEncoder(in), json.NewDecoder(out)}
	return nil
}

func (p *process) close() error {
	if p.cmd == nil {
		return nil
	}
	p.input.Close()
	err := p.cmd.Wait()
	*p = process{}
	return err
}

func (p *process) run(command func() *exec.Cmd, name string) *result {
	if p.cmd == nil {
		if err := p.start(command()); err != nil {
			return &result{Path: name, Outcome: broken, Detail: err.Error()}
		}
	}
	var res *result
	err := p.send.Encode(name)
	if err == nil {
		err = p.receive.Decode(&res)
	}
	if err == nil {
		return res
	}
	if status := p.close(); status != nil {
		var exit *exec.ExitError
		if errors.As(status, &exit) && exit.ExitCode() == timeoutExit {
			return timeoutResult(name)
		}
		err = status
	}
	return &result{Path: name, Outcome: broken, Detail: "worker: " + err.Error()}
}
