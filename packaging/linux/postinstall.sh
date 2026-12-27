#!/bin/sh
# Gives access to a keyboard that is already connected. Without a running udev, as in a
# container, the rule applies at the next start.
if [ -S /run/udev/control ]; then
	udevadm control --reload || true
	udevadm trigger --subsystem-match=hidraw || true
fi
