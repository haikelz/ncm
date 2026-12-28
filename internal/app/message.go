package app

import (
	"context"
	"errors"
	"log/slog"
	"unicode"
	"unicode/utf8"

	"ncm/internal/hid"
	"ncm/internal/noir"
)

var messages = []struct {
	err  error
	text string
}{
	{
		err:  hid.ErrNotFound,
		text: "No Timeless82 found on USB. Connect the cable and set the switch under the keyboard to wired mode.",
	},
	{
		err:  hid.ErrDongleOff,
		text: "No Timeless82 found on the cable. To use the 2.4G dongle, turn it on on the NCM page. Otherwise connect the cable and set the switch under the keyboard to wired mode.",
	},
	{
		err:  hid.ErrNoPermission,
		text: "NCM has no permission to open the keyboard. Unplug the cable and plug it back in. If you built NCM yourself, first install the udev rule from the README.",
	},
	{
		err:  hid.ErrMacBlocked,
		text: "macOS blocks NCM from the keyboard. Allow NCM under System Settings, Privacy & Security, Input Monitoring, then quit and reopen NCM.",
	},
	{
		err:  hid.ErrBusy,
		text: "Another NCM is using the keyboard. Wait a few seconds and try again.",
	},
	{
		err:  hid.ErrDisconnected,
		text: "The keyboard was disconnected. Check the cable and try again.",
	},
	{
		err:  context.DeadlineExceeded,
		text: "The keyboard did not answer. Unplug the cable, plug it back in and try again. If you use the dongle, press a key to wake the keyboard first.",
	},
	{
		err:  noir.ErrNotKept,
		text: "The keyboard did not keep the settings. Try again.",
	},
	{
		err:  noir.ErrUnknownSettings,
		text: "The keyboard has settings that NCM does not know, so NCM changed nothing.",
	},
	{
		err:  errReleases,
		text: "NCM could not look for a new version. Check your internet connection and try again.",
	},
	{
		err:  ErrBackup,
		text: "NCM could not save a backup, so it changed nothing. Check that your disk has free space.",
	},
	{
		err:  ErrRecord,
		text: "The keyboard was changed, but NCM could not record it. Check that your disk has free space, then save again.",
	},
}

// message turns an error into text for the page. The page never sees the text of an error that
// was not written for it, so everything else goes to the log.
func message(doing string, err error) string {
	var refusal *noir.Refusal
	if errors.As(err, &refusal) {
		return sentence(refusal.Reason)
	}

	slog.Error("operation failed", "operation", doing, "error", err)
	for _, m := range messages {
		if errors.Is(err, m.err) {
			return m.text
		}
	}

	return "Something went wrong. Try again, or start NCM from a terminal to see the cause."
}

func sentence(s string) string {
	if s == "" {
		return ""
	}

	first, size := utf8.DecodeRuneInString(s)

	return string(unicode.ToUpper(first)) + s[size:] + "."
}
