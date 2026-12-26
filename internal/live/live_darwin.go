package live

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Sources has no music, screen or notifications, because macOS gives those only to apps built
// with its own frameworks.
var Sources = []Source{cpuSource}

var Displays = []Display{cpuDisplay}

// watchLoad reports the share of CPU time in use, from 0 to 1.
func watchLoad(ctx context.Context, report func(load float64)) error {
	cmd := exec.CommandContext(ctx, "top", "-l", "0", "-n", "0", "-s", "1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("read CPU load: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("read CPU load: %w", err)
	}

	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if load, ok := parseLoad(lines.Text()); ok {
			report(load)
		}
	}

	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}

	return fmt.Errorf("read CPU load: top ended: %w", err)
}

// parseLoad reads a line such as "CPU usage: 3.57% user, 14.28% sys, 82.14% idle".
func parseLoad(line string) (float64, bool) {
	rest, ok := strings.CutPrefix(line, "CPU usage:")
	if !ok {
		return 0, false
	}

	for part := range strings.SplitSeq(rest, ",") {
		if value, ok := strings.CutSuffix(strings.TrimSpace(part), "% idle"); ok {
			idle, err := strconv.ParseFloat(value, 64)

			return 1 - idle/100, err == nil
		}
	}

	return 0, false
}
