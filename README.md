# NCM: Noir Control Management

NCM configures a Noir Timeless82 v1 over its USB cable. It has an app for Linux and macOS, a command
line, and a web interface that runs on your own computer.

**Reading, settings changes, restoring settings and pictures work on a real keyboard.** Keymaps, macros and
per-key colors have only been tried against the built-in simulator. **The macOS app has been built but never run.** The
protocol comes from reading Noir's Windows app; see [docs/PROTOCOL.md](docs/PROTOCOL.md).

## What it does

- Lighting: 20 effects, brightness, speed, direction, color, and five per-key color sets
- Keys: remap every key except Fn, including shortcuts, media keys and macros
- Macros: record, rename, edit delays, and choose how a key runs them
- Display: import a picture or GIF, or draw, with up to 64 frames; the panel is black and white. Every
  picture is resized to fill the 128 × 64 frame. You choose the part to show by dragging a frame over it and
  zooming. It can also be stretched, or shown whole with bars.
  You can also switch the display to the status screen or one of the three built-in animations.
- Settings: polling rate, N-key rollover, Windows key lock, WASD swap, display clock
- Battery level, backup and restore

## Install on Linux

You need Go 1.27.3 or later to build it, and GTK 4.14 or later with WebKitGTK 6.0 to run it.

```sh
make install         # adds NCM to your app menu, and ncm and ncm-desktop to ~/.local/bin
sudo install -m 644 packaging/linux/70-noir-timeless82.rules /etc/udev/rules.d/
sudo udevadm control --reload
```

Set the keyboard to wired mode, then unplug it and plug it back in. `make uninstall` removes the app.

The rule lets the logged-in user open the keyboard's configuration interface. That interface also
carries typed keys, so any program you run could then read them. NCM discards them.

## Install on macOS

You need macOS 13 or later. `make macos` builds `dist/NCM-macos.zip`, on Linux or macOS, for Apple
silicon and Intel. It needs `zip` and
[`rcodesign`](https://github.com/indygreg/apple-platform-rs/releases) on your `PATH`.

1. Unzip it and move `NCM.app` to Applications.
2. Open it. macOS blocks it the first time, because it is not signed with an Apple certificate. Allow it
   under System Settings, Privacy & Security, with Open Anyway.
3. Allow NCM under System Settings, Privacy & Security, Input Monitoring, then quit and reopen it. macOS
   asks for this because the configuration interface also carries typed keys. A new build needs this
   permission again.

## Use the command line

Start with `probe`. It reads the keyboard and changes no setting.

```sh
ncm probe
ncm serve            # the interface in a browser, at http://127.0.0.1:8282
ncm serve --sim      # the same interface with a simulated keyboard
ncm help             # every command
```

## Safety

- NCM writes only to firmware 1.06, and only when the keyboard's key table is the expected one.
  Otherwise it stays read-only and says why.
- It saves a backup before the first change each time it starts, in `~/.config/ncm/backups`,
  or `~/Library/Application Support/ncm/backups` on macOS.
- A backup holds the settings block and what NCM itself wrote. It cannot hold a keymap, macros, colors
  or pictures that the Windows app wrote, because NCM does not read them yet. **Saving a
  keymap in NCM replaces the whole keymap.**
- Fn cannot be remapped, to keep the keyboard's own Fn shortcuts reachable.
- NCM contains no firmware update command.
- The web interface listens only on this computer and rejects requests from other websites.

## Not done

- A different startup picture. The NOIR logo is part of the firmware.
- Lighting that follows sound or the colors on screen. The Windows app streams it with command `12`.
- Wireless configuration. NCM needs the cable.
- Power off, restart, and switching between cable, Bluetooth and 2.4G. The keyboard has no command for
  them; the switch under it decides. See [docs/PROTOCOL.md](docs/PROTOCOL.md).
- Keyboards other than the v1. The v2 has a different, color display.

## Technical debt

- The simulator encodes the same reading of the protocol as the code it tests, so passing tests do not
  prove that reading right.
- Several values are assumptions, listed in `docs/PROTOCOL.md` under "What to check next on hardware".
- The `state.json` file next to the backups is the only record of the keymap, macros and colors. It becomes wrong if
  another program changes the keyboard.
- The app window uses [mygo](https://github.com/egoist/mygo) v1.0.0-beta.16, a beta. Its settings are in
  `mygo.json`, and a later version may change them.
- The key layout is fixed in `internal/noir/keys.go` for the 82-key ANSI board.

## Develop

```sh
make test
```
