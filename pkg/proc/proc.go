/*
Package proc runs external commands with a deadline and terminates the process group they create,
so that a tool which delegates work to a helper cannot outlive the call that started it. On Linux,
the commands run with the highest OOM score, so that the kernel ends them first when memory runs out.
Tail keeps the end of their log and error output, and Head the start of output that carries a result,
within a fixed size.
*/
package proc

import (
	"errors"
	"os/exec"
	"sync/atomic"
	"time"
)

// ErrTimeout is returned when a command did not finish within its deadline.
var ErrTimeout = errors.New("command timed out")

// KillGrace is how long a terminated process tree is given to exit on its own before it is
// killed outright, and how long the command is then given to release the pipes it writes to.
var KillGrace = 5 * time.Second

// Killed is called, if set, with the name of a command that Run started when the command ended by a SIGKILL that Run
// did not send, e.g. because the kernel ended it when memory ran out.
var Killed func(name string)

// Run starts the given command and waits for it to finish, terminating it and everything that
// stays in its process group when the timeout expires. A timeout below or equal to zero runs the
// command without a deadline. The command must not have been started yet. Unless Limit already
// changed it, it runs with ConverterLimits where Limit can apply them, i.e. on Linux with /bin/sh.
func Run(cmd *exec.Cmd, timeout time.Duration) error {
	if cmd == nil {
		return errors.New("command is nil")
	} else if cmd.Process != nil {
		return errors.New("command was already started")
	}

	if !Limited(cmd) {
		Limit(cmd, ConverterLimits)
	}

	// A command whose context ends is killed by its Cancel function, which is not reported.
	var canceled atomic.Bool

	if cancel := cmd.Cancel; cancel != nil {
		cmd.Cancel = func() error {
			canceled.Store(true)
			return cancel()
		}
	}

	if timeout <= 0 {
		return reportKilled(cmd, cmd.Run(), &canceled)
	}

	// Put the command in its own process group, so that the helpers it spawns can be signaled
	// together with it rather than being reparented and left running.
	setProcessGroup(cmd)

	// Output is collected through pipes, and Wait does not return while anything still holds
	// the write end. A descendant that left the process group would otherwise keep the caller
	// waiting for as long as it runs, which is the case the deadline exists to prevent.
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = KillGrace
	}

	if err := cmd.Start(); err != nil {
		return err
	}

	// Resolved once, while the process is certainly alive: after Wait reaps it, Getpgid can no
	// longer tell whether the id is still this command's. The number itself stays pinned for as
	// long as the group has members, which is what makes the escalation below safe.
	group := processGroup(cmd)

	done := make(chan error, 1)

	go func() { done <- cmd.Wait() }()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case err := <-done:
		return reportKilled(cmd, err, &canceled)
	case <-timer.C:
	}

	// A command that finished as the timer fired reports what it did, rather than a deadline
	// it did not actually miss.
	select {
	case err := <-done:
		return reportKilled(cmd, err, &canceled)
	default:
	}

	// Ask the process group to quit, then wait for the command to report. Wait is what releases
	// the pipes and reaps the children, so it has to run whether or not the signal was accepted.
	terminateProcessGroup(group)

	grace := time.NewTimer(KillGrace)
	defer grace.Stop()

	reaped := false

	select {
	case <-done:
		reaped = true
	case <-grace.C:
	}

	// The group is killed even once the command itself has been reaped, because a descendant that
	// did not accept the termination request is still in it. Reaping the leader does not release
	// the group id while the group has members, so the signal reaches this tree or nothing at all.
	killProcessGroup(group)

	if !reaped {
		<-done
	}

	return ErrTimeout
}

// reportKilled calls Killed if err reports that the command ended by a SIGKILL and its Cancel function was not
// called, and returns err.
func reportKilled(cmd *exec.Cmd, err error, canceled *atomic.Bool) error {
	if handler := Killed; handler != nil && !canceled.Load() && killedBySignal(err) {
		handler(Name(cmd))
	}

	return err
}
