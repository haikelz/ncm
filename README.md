<div align="center">
  <img src="packaging/icon.svg" width="72" height="72" alt="" />
  <h1>NCM</h1>
  <p>Noir Control Management: change the lights, keys, macros and display of your Noir Timeless82 on Linux and macOS.</p>
</div>

![The Lighting page, with every key painted in its own color](docs/images/lighting.png)

Noir's own software for the Timeless82 runs only on Windows. NCM does the same job on Linux and macOS, and adds lights
that follow your computer, layers, and keys that change with the app you use. It works without an account or an internet
connection. NCM is an independent project and is not made by Noir.

- [Check that your keyboard fits](#check-that-your-keyboard-fits)
- [What you can do](#what-you-can-do)
- [Install on Linux](#install-on-linux) or [on macOS](#install-on-macos)
- [Use NCM](#use-ncm)
- [Keep your settings safe](#keep-your-settings-safe)
- [Fix a problem](#fix-a-problem)
- [What NCM cannot do](#what-ncm-cannot-do)
- [Use the command line](#use-the-command-line)
- [Build and install from source](#build-and-install-from-source)
- [Develop NCM](#develop-ncm)

## Check that your keyboard fits

| You need | How to check |
| --- | --- |
| A Noir Timeless82 **v1** | Its small display is black and white. The v2 has a color display and does not work with NCM. |
| Firmware 1.06 | NCM shows the version at the top right. With another version, NCM shows your settings but changes nothing. |
| The USB cable | Set the switch under the keyboard to wired mode. NCM cannot reach the keyboard over Bluetooth. The [2.4G dongle](#use-the-24g-dongle) is an experiment. |
| Linux, or macOS 13 or later | On Windows, use Noir's own software. |

## What you can do

| Page | What it changes | Tried on a real keyboard |
| --- | --- | --- |
| Lighting | 20 effects, brightness, speed, direction and color | Yes, with one effect |
| Lighting, Custom | A color for each key, in five sets | Not yet |
| Lighting, Live lights | Keys that follow music, your screen, notifications, CPU load or the app in front | The keyboard accepts the colors; how they look is not confirmed |
| Keys | What each key does, including shortcuts, media keys and macros | Not yet |
| Rules (Linux) | Keys with a second job while held, layers, and different keys and lights for each app | Not yet |
| Macros | Recorded key presses that one key plays back | Not yet |
| Display | Your own picture, GIF or drawing | Yes |
| Display, Live display | The song that plays, or a graph of CPU load | Not yet |
| Display | The status screen and three built-in animations | Not yet |
| Settings | Polling rate, N-key rollover, Windows key lock, WASD swap, clock | Partly |
| Settings, Backup | Saves and restores settings, keys, macros and key colors | Saving works; restoring keys, macros and colors is not tried yet |
| Settings, Share | Puts lights, keys and macros in one file for another Timeless82 | Not yet |
| NCM | Background, start at login, the dongle and new versions | Dongle: not yet |

"Not yet" means that the feature works with NCM's simulated keyboard only. **The macOS app opens
on a Mac, but nobody has tried it with a keyboard there yet.** On macOS, live lights and the live display can follow CPU load only, and there are no rules.

## Install on Linux

You need a 64-bit Intel or AMD computer.

1. Download NCM for your system. All files are on the [releases page](https://github.com/haikelz/ncm/releases/latest).

   | System | Download |
   | --- | --- |
   | Ubuntu 24.04 or later, Debian 13 or later | [ncm-linux-amd64.deb](https://github.com/haikelz/ncm/releases/latest/download/ncm-linux-amd64.deb) |
   | Fedora | [ncm-linux-amd64.rpm](https://github.com/haikelz/ncm/releases/latest/download/ncm-linux-amd64.rpm) |
   | Arch Linux, CachyOS | [ncm-linux-amd64.pkg.tar.zst](https://github.com/haikelz/ncm/releases/latest/download/ncm-linux-amd64.pkg.tar.zst) |

2. Open a terminal and install the file. It asks for your password.

   | System | Command |
   | --- | --- |
   | Ubuntu, Debian | `sudo apt install ~/Downloads/ncm-linux-amd64.deb` |
   | Fedora | `sudo dnf install ~/Downloads/ncm-linux-amd64.rpm` |
   | Arch Linux, CachyOS | `sudo pacman -U ~/Downloads/ncm-linux-amd64.pkg.tar.zst` |

3. Set the switch under the keyboard to wired mode and connect the cable.
4. Open **NCM** from your app menu. The firmware version and battery level appear at the top right.

> [!NOTE]
> The package lets the person at this computer configure the keyboard, by cable or through its dongle. The channel that
> carries settings also carries the keys you type, so any program you run could read them. NCM discards them. The same
> holds for other keyboards that use the same dongle.

To update NCM, download the new file and repeat step 2. NCM does not update itself, but it can
[tell you about new versions](#hear-about-new-versions).

To remove NCM, run `sudo apt remove ncm`, `sudo dnf remove ncm` or `sudo pacman -R ncm`. Your backups stay in
`~/.config/ncm`. If you installed the GNOME extension, remove it with
`gnome-extensions uninstall ncm-focus@haikelz.github.io`.

On another system, or on an ARM computer, [build NCM yourself](#build-and-install-from-source).

## Install on macOS

1. Download [NCM-macos.zip](https://github.com/haikelz/ncm/releases/latest/download/NCM-macos.zip), for Apple silicon and
   Intel.
2. Open the downloaded file and move **NCM** to Applications.
3. Open NCM. macOS blocks it the first time, because it has no Apple certificate. Go to System Settings, Privacy &
   Security, and choose **Open Anyway**.
4. In System Settings, Privacy & Security, Input Monitoring, allow NCM. Then quit NCM and open it again.

macOS asks for Input Monitoring because the channel that carries settings also carries the keys you type. NCM discards
them. You must repeat steps 3 and 4 after each update.

## Use NCM

Choose what you want on a page, then press the button that applies, saves or sends it. Nothing reaches the keyboard
before that.

### Change the lights

Open **Lighting**, pick an effect and press **Apply lighting**. To color keys one by one, pick **Custom**, choose a
color, click the keys above, then press **Save and show colors**.

You can prepare five color sets. NCM keeps them on your computer, because the keyboard has room for one. When you choose
another **Color set** and press **Apply lighting**, NCM sends that set to the keyboard.

### Make the lights follow your computer

![The Live lights choices, with Music selected](docs/images/live-lights.png)

Under **Live lights** on the same page, choose what the keys follow and press **Apply live lights**. Your saved
lighting comes back when you choose **Off** or quit NCM. NCM starts the same live lights again each time it opens, until
you choose **Off**. Screen is the exception, because your desktop must ask you each time.

| Choice | What the keys do | What it needs |
| --- | --- | --- |
| Music | Show bars that follow the sound, low notes on the left | The packages below |
| Screen | Take the colors of your screen. Your desktop asks which screen to share. | The packages below |
| Notifications | Flash when a notification arrives | Nothing |
| CPU load | Fill from the left, from green to red | Nothing |
| App colors | Show the color set you chose for the app in front | The [setup for apps](#change-keys-and-lights-for-each-app) |

On Ubuntu, Debian and Fedora, these packages come with NCM. If NCM asks for them, install them:

| System | For Music | For Screen |
| --- | --- | --- |
| Debian, Ubuntu | `pulseaudio-utils` | `gstreamer1.0-tools gstreamer1.0-plugins-base gstreamer1.0-pipewire` |
| Fedora | `pulseaudio-utils` | `gstreamer1 gstreamer1-plugins-base pipewire-gstreamer` |
| Arch Linux | `libpulse` | `gstreamer gst-plugins-base gst-plugin-pipewire` |

On macOS, only CPU load is available.

### Change what a key does

![The Keys page, with Caps Lock changed to Esc](docs/images/keys.png)

1. Open **Keys** and click a key on the picture.
2. Choose its new action. **With** adds Ctrl, Shift, Alt or the Windows key.
3. Press **Save keymap**.

**Set every key to factory** puts all keys back. The Fn key always keeps its own action, so the keyboard's Fn shortcuts
keep working.

The page reads the keys, macros and colors from the keyboard each time it opens, so it also shows what you changed in the
Windows software. A key marked **Unknown** has an action that NCM cannot name. NCM keeps it until you choose another one.

### Change keys with rules

![The Rules page, with Caps Lock as Esc and Ctrl, and Space as a layer of arrow keys](docs/images/rules.png)

Rules do what the keyboard cannot do itself. For example, Caps Lock can be Esc when you tap it and Ctrl when you hold
it, or Space can turn H, J, K and L into arrow keys while you hold it. Rules work on Linux, through the cable, while
NCM runs.

> [!WARNING]
> After step 1, any program you run can read everything you type on this keyboard, and can type for you. Skip rules for
> keys if you do not want that. Everything else in NCM works without step 1.

1. Open **Rules** and press **Allow, and ask for my password**. You do this once. When NCM already has the permission,
   the button is not there.
2. Press **Add a held key** and choose what the key does when tapped and when held.
3. Press **Turn key rules on**, which also saves them. NCM turns them on again each time you open it, until you turn
   them off.

A key counts as held after 0.2 seconds, or sooner if you press and release another key meanwhile.

If you unplug the cable, the rules stop. Turn them on again after you plug it back in.

To undo step 1, delete `/etc/udev/rules.d/71-noir-timeless82-keys.rules` and restart the computer.

<details>
<summary>Do step 1 in a terminal instead</summary>

```sh
sudo cp /usr/share/ncm/71-noir-timeless82-keys.rules /etc/udev/rules.d/
sudo udevadm control --reload
sudo modprobe uinput
sudo udevadm trigger --sysname-match=uinput
```

Then unplug the keyboard's cable and plug it back in.

</details>

### Change keys and lights for each app

This works on the GNOME desktop only, version 46 to 51. GNOME does not tell programs which app is in front, so NCM
adds a small extension that does.

1. Open **Rules** and press **Install the GNOME extension**. Then log out and in again.
2. Press **Add an app** and choose an open app from the list.
3. Choose a color set for it under **Lights**, or press **Add a key** to change what a key does.
4. Press **Save rules**.
5. For lights, open **Lighting**, choose **App colors** under Live lights and press **Apply live lights**. For keys,
   follow [Change keys with rules](#change-keys-with-rules) from step 1.

Only keys need the permission described there. Lights work without it.

### Record a macro

A macro is a series of key presses that one key plays back.

1. Open **Macros**, press **New macro** and give it a name.
2. Press **Record keys**, type, then press **Stop recording**. You can change the delays.
3. Press **Save macros**.
4. Open **Keys**, click the key that will run the macro, and choose the macro as its action.

### Put a picture on the display

![The Display page, with a picture and the part of it that the keyboard shows](docs/images/display.png)

1. Open **Display** and choose an image or GIF. You can also draw on the preview.
2. NCM resizes the picture to fill the display. Drag the frame to choose which part to show, and scroll or pinch to
   zoom.
3. Press **Send to display**.

The display has 128 × 64 dots, and each dot is only on or off. **Imitate shades with dots** makes color pictures easier
to recognize. A GIF can have up to 64 frames.

To show the status screen or a built-in animation instead, choose it at the top of the page and press **Switch
screen**.

### Show the song or CPU load on the display

Under **Live display** on the Display page, choose **Song title** or **CPU graph** and press **Apply live display**.
It replaces your pictures on the keyboard. When you turn it off, the last picture stays.

Each new picture wears the keyboard's storage a little. NCM therefore changes the display at most 100 times a day, and
draws the graph every 10 minutes. The song title works on Linux only. Titles in right-to-left scripts, such as Arabic,
are not drawn correctly.

### Change other settings

| Setting | What it does |
| --- | --- |
| Polling rate | How often the keyboard reports to the computer. 1000 Hz is the fastest. |
| N-key rollover | Reports every key you hold down at the same time. |
| Lock the Windows key | Stops the Windows key from interrupting a game. |
| Swap WASD and arrows | Makes W, A, S and D work as arrow keys, and the reverse. |
| Display clock | Sets the keyboard's clock to your computer's time. |

### Share your setup

Open **Settings** and press **Save a setup file**. The file goes to your Downloads folder. It holds your lights, the color
set in use, your keys and your macros. It leaves out actions marked Unknown, pictures, rules and other settings.

To use a file, press **Use a setup file**. It replaces those parts on your keyboard, after NCM saves a backup.

> [!WARNING]
> A macro can type anything on your computer. Use only setup files from people you trust.

### Keep NCM running in the background

Open **NCM**, the last page. **Keep NCM running when I close its window** lets live lights, the live display and key rules
continue. **Start NCM in the background when I log in** brings back your live lights and key rules without showing the
window.

To see the window again, open NCM from your app menu. Some desktops also show an NCM icon; GNOME needs the AppIndicator
extension for that. To stop NCM completely, press **Quit NCM** on the same page.

### Use the 2.4G dongle

> [!WARNING]
> Nobody has tried this with a real Timeless82 dongle yet. Many keyboards use the same kind of dongle, and a wrong one may
> type random keys when NCM talks to it. Turn this on only with the dongle of your Timeless82.

1. Open NCM once with the cable connected, so that it recognizes your keyboard. Without this, NCM only shows settings
   through the dongle and changes nothing.
2. Open the **NCM** page and turn on **Use the dongle when the cable is not connected**.
3. Set the switch under the keyboard to 2.4G and unplug the cable. If NCM is already open, close its
   window and open it again.

Live lights and key rules still need the cable.

### Hear about new versions

Open **NCM** and turn on **Look for a new version when NCM opens**, or press **Look now**. NCM then asks github.com for
the newest version number and shows a download button when there is one. This is off until you turn it on, and it is the
only thing NCM uses the internet for.

## Keep your settings safe

- **NCM saves a backup before its first change each time you open it.** You can also save one under **Settings**.
- To go back, open **Settings**, press **Restore a backup** and choose a file.
- Backups are in `~/.config/ncm/backups` on Linux and `~/Library/Application Support/ncm/backups` on macOS.
- A backup holds the keyboard's settings, keymap, macros and key colors, including what the Windows software wrote. It
  does not hold the pictures on the display. Restoring one does not change your rules.
- NCM changes only keyboards that it recognizes: firmware 1.06 with the expected keys. It never changes the firmware.
- To give your setup to someone else, use a [setup file](#share-your-setup). A backup fits only your own keyboard.
- NCM's page opens only on your own computer and refuses requests from other websites.

## Fix a problem

| What you see | What to do |
| --- | --- |
| "No Timeless82 found" | Connect the cable and set the switch under the keyboard to wired mode. Then press **Try again**. |
| "NCM has no permission to open the keyboard" (Linux) | Unplug the cable and plug it back in. If you built NCM yourself, do step 3 of [Build and install from source](#build-and-install-from-source). |
| "macOS blocks NCM from the keyboard" | Allow NCM under Input Monitoring, then quit and reopen it. |
| "NCM has no permission to change typed keys" | Do step 1 of [Change keys with rules](#change-keys-with-rules). |
| "The permission is set, but not active yet" | Unplug the cable and plug it back in. |
| "NCM cannot check this keyboard's firmware through the dongle" | Open NCM once with the cable connected. Then use the dongle again. |
| "Another program already changes this keyboard's keys" | Close other key remappers, such as keyd, kanata or Input Remapper. |
| "NCM cannot see which app is in front" | Follow the [setup for apps](#change-keys-and-lights-for-each-app). Log out and in after you install the extension. |
| "The display changed 100 times today" | Wait until tomorrow. You can still send your own pictures. |
| "Another NCM is using the keyboard" | Wait a few seconds and try again. If it stays, close other NCM windows and stop `ncm serve`. |
| "The keyboard did not answer" | Unplug the cable, plug it back in and try again. With the dongle, press a key to wake the keyboard, then try again. |
| "NCM only reads from this keyboard" | Your firmware is not 1.06. NCM changes nothing, to protect the keyboard. |
| The NCM window does not open (Linux) | Run `ncm-desktop` in a terminal to see the error. On Ubuntu, install the download: Ubuntu blocks the window of an NCM that you built yourself. |
| `ncm: command not found` | If you built NCM yourself, add `~/.local/bin` to your `PATH`. The macOS download has no `ncm` command. |

## What NCM cannot do

The keyboard itself has no way to do these:

- Accept settings over Bluetooth. Its firmware ignores them in that mode.
- Turn off, restart, or switch between cable, Bluetooth and 2.4G. The switch under the keyboard decides.
- Replace the NOIR logo at startup, which is part of the firmware.
- Show color or gray on the display.

## Use the command line

The Linux packages also install the `ncm` command. Start with `probe`, which changes nothing.

| Command | What it does |
| --- | --- |
| `ncm probe` | Shows what the keyboard reports |
| `ncm serve` | Opens the same pages in a browser, at http://127.0.0.1:8282 |
| `ncm light --mode Normal --color '#ff0000' --rainbow=false` | Changes the lights |
| `ncm live music` | Makes the lights follow `music`, `screen`, `notifications` or `cpu` until you press Ctrl+C |
| `ncm live --display song` | Makes the display follow `song` or `cpu` |
| `ncm rules` | Turns your saved key rules on until you press Ctrl+C |
| `ncm set --polling 1000 --screen Status` | Changes settings or the display's screen |
| `ncm keys CapsLock=Esc` | Replaces the whole keymap |
| `ncm screen picture.png` | Sends a picture or GIF to the display |
| `ncm clock` | Sets the display's clock |
| `ncm backup`, `ncm restore FILE` | Saves or restores settings, keys, macros and key colors |
| `ncm export FILE`, `ncm import FILE` | Saves a setup file to share, or uses one |
| `ncm help` | Lists every command and option |

## Build and install from source

Do this only if there is no download for your system.

1. Install [Go](https://go.dev/dl/) 1.27.3 or later, `git` and `make`. On Linux, also install WebKitGTK 6.0 and GTK 4.14
   or later.
2. Download and install NCM. On a Mac, run `make macos` as the last command instead, then unzip `dist/NCM-macos.zip`.

   ```sh
   git clone https://github.com/haikelz/ncm.git
   cd ncm
   make install
   ```

3. On Linux, allow your user account to configure the keyboard, then replug the cable:

   ```sh
   sudo install -m 644 packaging/linux/70-noir-timeless82.rules /etc/udev/rules.d/
   sudo udevadm control --reload
   ```

`make install` puts NCM in `~/.local`, and `make uninstall` removes it. To allow [key rules](#change-keys-with-rules) in a
terminal, copy `internal/remap/71-noir-timeless82-keys.rules` instead of the file in `/usr/share/ncm`.

## Develop NCM

You can work on NCM without a keyboard. The simulator answers the same commands and changes nothing on a real one:

```sh
make build
dist/ncm serve --sim    # open http://127.0.0.1:8282
```

The page shows "Firmware 1.06 · profile 1 · battery 79%, charging".

| Command | What it does |
| --- | --- |
| `make lint` | Checks formatting and code; needs [golangci-lint](https://golangci-lint.run) 2 and Node.js |
| `make test` | Runs `go vet` for Linux and macOS, and the tests with the race detector |
| `make build` | Builds `dist/ncm` and the desktop app |
| `make packages` | Builds the Linux packages in `dist/packages`; needs a 64-bit Intel or AMD computer |
| `make macos` | Builds `dist/NCM-macos.zip`; on Linux it needs [`rcodesign`](https://github.com/indygreg/apple-platform-rs/releases) and `zip` |

| Folder | What it holds |
| --- | --- |
| `main.go` | The command line |
| `desktop/` | The app window, made with [mygo](https://github.com/egoist/mygo) and set up in `mygo.json` |
| `internal/app/` | Backups, safety checks, the local web server and its pages |
| `internal/noir/` | The keyboard's protocol, pictures, macros and the simulator |
| `internal/live/` | What the lights and the display can follow |
| `internal/remap/` | Rules for typed keys |
| `internal/focus/` | The GNOME extension that names the app in front |
| `internal/hid/` | USB access on Linux and macOS |
| `packaging/` | The icon, the Linux packages and permission rules, and a check that the app opens |

[docs/PROTOCOL.md](docs/PROTOCOL.md) describes the keyboard's commands, how each one was found and what is still
unproven. Read [AGENTS.md](AGENTS.md) before you change code.

### Known limits of the code

- The simulator and the code it tests share one reading of the protocol, so passing tests do not prove that reading
  right.
- The keyboard stores no macro names and only one color set. The names and the other four sets are in `state.json`, next
  to the backups. A macro that another program wrote is called Macro 1, Macro 2 and so on.
- The page reads the keyboard when it opens. If another program changes the keyboard after that, reload the page before
  you save.
- Rules name keys by what they type from the factory, so a rule for Caps Lock does not apply after the keymap changes
  that key.
- The key layout in `internal/noir/keys.go` covers only the 82-key ANSI board.
- mygo is a beta (v1.0.0-beta.16), so a later version may need changes here.

### Publish a release

1. Change `version` in `mygo.json`, commit it and push it to `master`.
2. Wait until the [Build workflow](https://github.com/haikelz/ncm/actions/workflows/build.yml) passes.
3. Push a tag with the same version:

   ```sh
   git tag v0.2.0
   git push origin v0.2.0
   ```

GitHub then runs the tests, builds and opens the app on Linux and macOS, and publishes the downloads. If the tag and
the version differ, it publishes nothing.

## License

NCM is free to use, change and share under the [MIT License](LICENSE).
