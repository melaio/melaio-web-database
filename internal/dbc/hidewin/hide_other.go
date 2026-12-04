//go:build !windows

package hidewin

import (
	"context"
	"os/exec"
)

// Hide returns cmd unchanged: only Windows opens a console window for it.
func Hide(cmd *exec.Cmd) *exec.Cmd { return cmd }

func shell(ctx context.Context, line string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", line)
}
