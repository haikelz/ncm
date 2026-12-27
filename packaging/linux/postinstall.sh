#!/bin/sh
# Applies the package's permissions at once. Without a running udev or AppArmor, as in a
# container, they apply at the next start.
if [ -S /run/udev/control ]; then
	udevadm control --reload || true
	udevadm trigger --subsystem-match=hidraw || true
fi

profile=/etc/apparmor.d/ncm-desktop
if [ -f "$profile" ] && aa-enabled --quiet 2>/dev/null; then
	apparmor_parser --replace --write-cache "$profile" || true
fi
