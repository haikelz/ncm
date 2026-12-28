# Timeless82 v1 configuration protocol

These notes describe how NCM talks to a Noir Timeless82 v1, USB ID `320f:5055`, firmware 1.06.

What a real keyboard has confirmed so far:

| Commands | Result |
|---|---|
| `01`, `02`, `03`, `05`, `06`, `07`, `1a`, `1b` | Work as described. The keyboard reported 128 key positions, 24 macro blocks and all 82 factory bindings. Settings read back exactly as written |
| `08`, `0a`, `14` | Answer without an error. The keymap has the expected layout. The colors and macros were all zeros |
| `12`, `13` | Answer without an error and leave the saved settings alone. Nobody has confirmed yet that the colors show |
| `21` | Pictures show correctly, as the owner reports |
| `09`, `0b`, `15` | Not sent yet |

## Sources

Each section names its source with one of these labels.

- App: static decompilation of `app/NoirTimeless82.exe`, unpacked from the Windows installer
  (SHA-256 `e21f2f92e1f292a15d5dcb60c70a0fed865190a534d77b601e2deb78f7450f56`). Numbers such as
  `47da10` are function addresses in that file. The program was never run.
- Firmware: the unencrypted 1.06 image inside `Update/UpgradKit_RK_X67_NB_831_V106.exe`, also read
  only as data.
- Hardware: observed on the real keyboard through the kernel.
- Assumed: a conclusion that fits the evidence but that nothing states.

[PeriHub's EVision notes](https://github.com/hex-dump/perihub/blob/main/docs/protocols/evision.md)
describe the same packet family on other keyboards. PeriHub describes 64 bytes per settings profile and the app
uses 56. The 1.06 firmware agrees with PeriHub on the distance between profiles, so NCM follows the firmware.

## USB (hardware)

The keyboard is a full-speed device named `Telink USB Gaming Keyboard` with three HID interfaces.
Interface 1 has a vendor collection (usage page `FF1C`, usage `92`, report ID `04`) with 63 bytes in
each direction. Configuration packets use that report.

The same interface also reports typed keys, under report ID `01`. NCM drops every report except ID
`04`, and closes the interface after each operation. Only live lights keep it open.

## Packet (app: `47cde0`, `47da10`)

Requests and replies are 64 bytes.

| Byte | Meaning |
|---|---|
| 0 | `04`, the report ID |
| 1–2 | Sum of bytes 3 to 63, low byte first |
| 3 | Command |
| 4 | Number of data bytes, at most 56 |
| 5–6 | Offset, low byte first |
| 7 | `00` in a request; `ff` or `fe` in a reply means an error |
| 8–63 | Data |

A reply repeats the command in byte 3. The app waits up to one second for it.

## Commands (app, firmware)

The firmware 1.06 handler (`2001b9d0`) accepts only the commands in this table, except `17` and `1c`,
which it answers with an error. Rows without an app function come from the firmware alone.

| Command | Function | Meaning | NCM |
|---|---|---|---|
| `01` | `47da10` | Begin a change | yes |
| `02` | `47dc20` | End a change | yes |
| `03` | `47e050` | Read 34 bytes of device information | yes |
| `04` | | Overwrites the device information. **Do not send it** | no |
| `05` | `47fa80` | Read settings | yes |
| `06` | `47f800` | Write settings | yes |
| `07` | `47eac0` | Read the key table | yes |
| `08` | | Read the keymap that `09` writes | yes |
| `09` | `47e330` | Write the key table | yes |
| `0a` | | Read the per-key colors that `0b` writes | yes |
| `0b` | `47f2a0` | Write a per-key color set | yes |
| `0d` | | Clears held keys | no |
| `12` | `47f540` | Stream live key colors | yes |
| `13` | | Ends live key colors | yes |
| `14` | | Read the macros that `15` writes | yes |
| `15` | `47e5f0` | Write macros | yes |
| `17` | `47e880` | Called only from mouse code; this keyboard rejects it | no |
| `1a` | `47fd10` | Read the battery | yes |
| `1b` | `47ed60` | Read the LED number of each key | yes |
| `1c` | `47de40` | Not supported by this keyboard | no |
| `1f` | | Shows one live color on every key | no |
| `21` | `47f010` | Write display frames | yes |
| `aa` | `47ff00` | Starts a light test in one color. The app sends it before a battery read, probably meant for a wireless dongle | no |
| `ab` | | Sets the other light test flag | no |

Device information starts with `aa 55`. Byte 5 is the number of key positions. Byte 6 is the macro
memory size in blocks of 128 bytes.

Battery replies hold the percentage in byte 0 and the power state in byte 1, where 1 means charging
(app: `436ce0`). A real keyboard answered `4f 01 00 00 00 00`.

NCM reads `08`, `0a` and `14` for each backup and each time its page opens, so both hold what another program wrote. On a real
keyboard the keymap matched the factory table at 122 of 128 positions. The other six are not keys of the 82-key
board: position 72 held `00 88 60`, and positions 78, 79 and 81 to 83 held `20 00 00`.

Command `07` returns the factory key table and not the current one (firmware: it reads the table that a
factory reset copies from, and nothing writes to that table). NCM depends on this: it finds each key's
position by its factory binding. A new keymap starts from the current one, so positions without a key keep their
bytes.

## Power and connection mode (firmware)

**No command turns the keyboard off, restarts it, puts it to sleep or changes its connection mode.**

- The mode is 0 for Bluetooth, 1 for 2.4G and 2 for the cable. One instruction sets it (`20007a90`),
  during startup, from the input pin that reads the switch under the keyboard. Nothing stored can override it.
- USB is started only in mode 2 (`20007cc6`). In the wireless modes the cable only charges, so a
  computer cannot reach the keyboard through it.
- The restart function (`20006ff4`) is reached from wireless pairing, Fn shortcuts and firmware updates.
  Starting an update erases the update area first, so NCM does not use it. A restart would read the
  same switch again.

## Dongle and Bluetooth (firmware, app)

**The firmware accepts commands over the 2.4G dongle and ignores them over Bluetooth.** NCM can use the dongle when
the person turns that on. Nobody has tried it on a real one yet.

- The main loop calls the command handler (`2001b9d0`) in modes 1 and 2 (`20007fb4`, `2000802c`). The branch for
  Bluetooth, mode 0 (`20007f60`), never calls it.
- In mode 1 the radio code checks a packet's checksum and copies it into the buffer that cable commands use
  (`20001b44`). The handler runs, and the reply goes back by radio (`20010ecc`). The keyboard handles one
  command at a time (state at `gp+0x2d0`).
- The Windows app looks for a second keyboard, `320f:5088`, with the same usage page `ff1c`, usage `92` and report
  `04` (app: `402970`). That is EVision's stock 2.4G receiver.
  [Wireless-Device-Battery-Monitor](https://github.com/ferloom/Wireless-Device-Battery-Monitor/blob/main/src/drivers/evision.rs)
  reads the battery of related keyboards through it with command `1a`, with replies after up to about a second.
- The same project reports two problems with other keyboards on this receiver. One receiver that never answers typed
  each request as key presses into the window in front. Another returned the request itself long before the answer.
  NCM therefore never talks to a receiver by itself. A returned request ends NCM's first read with an error,
  because it does not start with `aa 55`.
- The USB version is the dongle's, so it says nothing about the keyboard. NCM records the device information (`03`) of a
  keyboard with firmware 1.06 on the cable, and changes settings over the dongle only when it reads the same bytes.
  Byte 4 is probably the low byte of the firmware version: a real keyboard with 1.06 answered `aa 55 00 00 06 80 18`,
  and the 1.06 image contains the same bytes. No other version has been compared.
- NCM waits three seconds for each reply, and does not send live colors over the dongle.
- Unknown: whether this keyboard's dongle has that ID, which of its interfaces takes commands, and whether large writes
  arrive complete.

## Settings block (app: `49b470`)

Each profile's block starts at profile × 64 and NCM uses its first 56 bytes, as the app does (firmware:
`2001bd00`). The app only writes profile 0. NCM uses the profile that byte 0 names. The firmware reads that
byte from profile 0's block and takes any value above 2 as 0 (`2000ad84`).

| Offset | Meaning |
|---|---|
| `00` | Active profile |
| `01` | Lighting effect, 1 to 20; `fe` during live effects |
| `02` | Brightness, 0 to 4 |
| `03` | Effect delay, 0 to 4; 0 is the fastest |
| `04` | Direction, 0 to 3; what each value looks like is unknown |
| `05` | Many colors |
| `06`–`08` | Red, green, blue |
| `13` | Swap WASD with the arrow keys |
| `14` | N-key rollover; 1 is assumed to mean on |
| `15` | Lock the Windows key |
| `16` | Polling rate: 0 is 1000 Hz, 1 is 500, 2 is 250, 3 is 125 |
| `19` | Color set chosen in the app, 0 to 4. The firmware never reads it |
| `21` | Display mode (firmware): 0 status screen, 1 rocket, 2 Timeless82 logo, 3 turntable, 4 uploaded frames. The app only ever writes 4. NCM writes 0 to 3 too, which has not been tried yet |
| `22` | Number of uploaded frames |
| `23`–`25` | Clock as seconds, minutes, hours in BCD |
| `27`–`28` | Time per frame in ms, low byte first |

NCM keeps every other byte as it was read. It reads the block back after a write and reports a
difference.

## Key table (app, firmware)

Each profile's keymap starts at profile × 384 (firmware: `2001be68` writes it and `2001c07c` reads it).
Each key position takes three bytes.

| Bytes | Action |
|---|---|
| `20 modifiers usage` | A key, with an optional modifier. Values are HID usages |
| `30 low high` | Media key, as a consumer usage |
| `40 value 00` | Power (1), sleep (2) or wake (4) |
| `70 macro trigger` | Macro: 0 once, 1 until released, 2 while pressed, 3 stops at once on release |
| `71 macro count` | Macro, repeated a number of times |
| `a0 01 00` | Fn |

## Macros (app: `49a7f0`)

Macro memory is written as a whole. All numbers have the low byte first.

1. Header, 16 bytes: `aa 55`, total length, number of macros, 10 unused bytes.
2. Offset of each macro, 2 bytes each.
3. Each macro: number of events (2 bytes), 2 unused bytes, then 4 bytes per event.

An event is a 2-byte delay in ms, a type and a code. Type 10 is a key, 9 a modifier and 1 a mouse
button. Bit 7 of the type is set for a press.

The keyboard stores no names. NCM finds a macro's name in its own record by comparing the events.

## Per-key colors (app, firmware)

Each profile's colors start at profile × 384 (firmware: `2001bdc8` writes them and `2001be24` reads them).
They hold red, green and blue for each LED number. Command `1b` gives the LED number of each key position.

A table must be written from its first byte. The firmware moves to a fresh flash area only when a write
starts exactly there.

The Windows app offers five color sets and writes set n at n × 512, which runs across the firmware's
384-byte tables. The Custom effect always shows the active profile's table (`2000b094`). NCM therefore keeps
the five sets on the computer and writes the chosen one to the active profile.

### Live colors (app, firmware, hardware)

Command `12` takes the same bytes as a color table, from offset 0, without a begin or end. It writes only to
working memory. The Timeless82's highest LED number is 89, so a picture of all keys is 270 bytes in five packets.
On a real keyboard, NCM sent 965 pictures in 10 seconds without an error, and the saved settings did not change. The
lighting effect was 20 (Off) during that test.

The keyboard also leaves live mode by itself when pictures stop (firmware: a counter at `gp+2d5`; its unit is
unknown), so NCM repeats an unchanged picture every 100 ms. Command `13` ends live mode at once.

## Display (app: `4a9b40`, `4a9e40`; firmware)

The panel is a monochrome OLED, 128 × 64 pixels, with one bit per pixel. It has no shades and no
color. The firmware sets it up with the command sequence of an SSD1306-type controller, and the
firmware's own pictures use the same frame format.

A frame is 1,024 bytes: columns from left to right, 8 bytes per column from top to bottom, with the
highest bit at the top. Frames follow each other in memory. NCM accepts 64 frames, because the 16-bit
offset cannot address more. The Windows app accepts 128, and its later frames overwrite the first
ones.

A write at offset 0 erases the whole picture area, 32 sectors of 4 KB, whatever the picture's size (firmware).
Flash chips typically last about 100,000 erases; this chip's own limit is unknown. NCM therefore makes at most
100 automatic changes a day.

### Startup picture (firmware)

**The startup picture cannot be changed.** At startup the firmware draws one fixed frame, the NOIR logo at
`2001f4cc`, for about two seconds (`20019530`; the time is worked out from the code, not measured). It then
switches to the saved display mode. No setting turns the logo off, and command `21` only writes the area for
uploaded frames (`a3000` to `c2fff`), which is outside the firmware. Replacing the logo would mean flashing
changed firmware, which NCM does not do.

## What to check next on hardware

1. Each lighting effect, speed and direction looks as its name says.
2. Restoring a full backup brings back changed keys, macros and colors. Reading them works, but the keyboard had no
   macros and no key colors at the time.
3. Per-key colors and macros appear as sent, and live colors are visible in every lighting effect.
4. N-key rollover on and off match what the keyboard does.
5. The dongle's USB ID and interfaces, then reading `03`, `05` and `1a` through it, before any write.
