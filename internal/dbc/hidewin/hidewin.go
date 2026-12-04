// Package hidewin starts child processes without a console window.
//
// The Windows build is a GUI app (-H windowsgui) with no console of its own,
// so every console program it runs (git, the AI CLIs, ssh…) would get a fresh
// console window that flashes up and closes. Command and CommandContext are
// drop-ins for the os/exec ones that keep it hidden; elsewhere they change
// nothing.
package hidewin

import (
	"context"
	"os/exec"
)

// Command is exec.Command with the console window hidden.
func Command(name string, args ...string) *exec.Cmd {
	return Hide(exec.Command(name, args...))
}

// CommandContext is exec.CommandContext with the console window hidden.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	return Hide(exec.CommandContext(ctx, name, args...))
}

// Shell runs a command line through the platform's shell: sh -c, or cmd.exe
// on Windows. cmd gets the line as it is (cmd /S /C "line"): the usual
// argument escaping would turn its quotes into \" that cmd does not read.
func Shell(ctx context.Context, line string) *exec.Cmd {
	return Hide(shell(ctx, line))
}
