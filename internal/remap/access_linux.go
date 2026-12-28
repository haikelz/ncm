package remap

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os/exec"
	"syscall"

	"ncm/internal/noir"
)

const (
	virtualKeyboard = "/dev/uinput"

	mayRead  = 4 // R_OK
	mayWrite = 2 // W_OK

	promptClosed = 126 // pkexec's exit code when the person closes the prompt
)

//go:embed 71-noir-timeless82-keys.rules
var accessRule []byte

// allowScript is fixed text that runs as root. It takes the rule from its input. The triggers
// apply the rule to the keyboard without unplugging it.
const allowScript = `set -e
umask 022
cat > /etc/udev/rules.d/71-noir-timeless82-keys.rules
udevadm control --reload
modprobe uinput
udevadm trigger --sysname-match=uinput
udevadm trigger --subsystem-match=input --property-match=ID_VENDOR_ID=320f
udevadm settle --timeout=5
`

// Allowed reports whether NCM may change typed keys. Without the keyboard it can only check the
// virtual one.
func Allowed() bool {
	if syscall.Access(virtualKeyboard, mayWrite) != nil {
		return false
	}

	nodes, err := keyboardNodes("/sys/class/input")
	if err != nil {
		return true
	}
	for _, node := range nodes {
		if syscall.Access(node, mayRead) != nil {
			return false
		}
	}

	return true
}

// Allow gives the person at this computer access to typed keys, after the system asks for a
// password.
func Allow(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "pkexec", "/bin/sh", "-c", allowScript)
	cmd.Stdin = bytes.NewReader(accessRule)
	out, err := cmd.CombinedOutput()

	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return noir.Refuse("this system has no pkexec to ask for your password; follow the README's steps for the terminal")
	case errors.As(err, &exit) && exit.ExitCode() == promptClosed:
		return noir.Refuse("the password prompt was closed, so nothing changed")
	case err != nil:
		return fmt.Errorf("allow typed keys: %w: %s", err, out)
	}

	if !Allowed() {
		return noir.Refuse("the permission is set, but not active yet; unplug the keyboard's cable and plug it back in")
	}

	return nil
}
