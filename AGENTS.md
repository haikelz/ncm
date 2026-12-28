# NCM

NCM configures a Noir Timeless82 v1 keyboard over USB, on Linux and macOS. `README.md` explains the product,
and `docs/PROTOCOL.md` the keyboard's commands.

## Map

- `main.go`: the command line
- `desktop/`: the app window, the icon and start at login, made with mygo
- `internal/app/`: backups, safety checks, the local web server, and the page in `web/`
- `internal/noir/`: the protocol, pictures, macros and the simulator
- `internal/live/`: what the lights and the display can follow
- `internal/remap/`: rules for typed keys, as a tested engine and the Linux input code around it
- `internal/focus/`: the GNOME extension that names the app in front, and its client
- `internal/hid/`: USB access, with one file per operating system
- `packaging/`: the icon, the Linux packages and permission rules, and the check that the app opens

NCM has no database and no accounts, so the layers below map to its packages: the page's handlers are in
`internal/app/server.go`, the domain logic in the other files of `internal/app`, and access to the keyboard in
`internal/noir`. `app.go` holds settings and backups, `live.go` live lights, `display.go` the live display, and
`rules.go` the rules for typed keys. `setup.go` holds setup files, `options.go` the choices about NCM itself, and
`update.go` the check for new versions.

## Commands

```sh
make lint     # formatting and static checks for Linux and macOS
make test     # go vet and the tests, with the race detector
make build    # dist/ncm and the desktop app
make packages # the Linux packages in dist/packages
```

Try changes with `ncm serve --sim`. The simulator never touches a real keyboard.

## Documentation

- When a change alters what a person sees or does, update `README.md` with it. Its readers include people who do not
  program.
- Pictures in `docs/images` show the page with `--sim`, 1120 pixels wide. Take them again when the page changes.
- `docs/PROTOCOL.md` says where each fact comes from. Do not call a command confirmed before a real keyboard showed it.

## Rules for the keyboard

- Ask the owner before you send a command to the real keyboard that NCM has not sent before.
- Never send command `04` or a firmware update command. They can damage the keyboard.
- Send changes only through `App.write`. It checks the firmware version and saves a backup first.
- Many keyboards share the dongle's USB ID, and a wrong one may type what NCM sends. Talk to a dongle only when
  `Options.Dongle` is on.
- Keep bytes that NCM cannot name. `Device.Contents` marks them with `Unknown:`, and saving writes them back.
- Text for the person using NCM goes through `noir.Refuse` or `internal/app/message.go`. The page never shows
  another error's text.
- Live lights use `Device.Paint`, which writes only working memory. A live display erases flash for each picture,
  so it goes through `App.updateDisplay` and its daily limit.
- Typed keys pass through `internal/remap` only. Never log, save or send them. The simulator and tests must not
  call `remap.Run` or `remap.Allow`.
- The configuration interface also carries typed keys. Drop every report except ID `04` where it is read.

<!-- AI-GUIDELINES:BEGIN -->
## AI Engineering Guidelines

Read `.agents/general.md` and `.agents/preferences.md` for every task. Then select the smallest matching context profile below. Do not read every installed companion by default. Precedence follows `.agents/general.md` §2: repository-local instructions win, then the `haikel-*` owner profile, then the other guidelines.

Follow every checklist below on every task, even before opening the files they cite, and check your diff against them before reporting the work as done.

### Core Checklist

These rules apply to every task. Each one summarizes a section of the installed
guidelines; open that section when the line is not enough. Repository-local
instructions still win (`.agents/general.md` §2).

- **Read-only unless asked.** Questions, reviews, plans, and diagnosis change no
  file. Change work touches only what the request needs and preserves unrelated
  work (`.agents/general.md` §3).
- **Find code with Trail-Code, run commands through RTK.** Install `trail` and
  `rtk` when missing, query the graft map before grepping, and prefix shell
  commands with `rtk` (`.agents/general.md` §4).
- **Smallest complete change.** No new dependency, helper, wrapper, or layer
  without a current need. "Every" and "all" mean an inventory of the whole
  scope, not a sample (`.agents/preferences.md` §1).
- **Formatter first, then rhythm.** Run the repository formatter, then add one
  blank line between execution phases. Keep an operation beside its error
  check, keep consecutive guards together, and never leave doubled blank lines
  or blank lines inside braces (`.agents/preferences.md` §2–3).
- **Vertical and keyed.** Expand calls, literals, and signatures with several
  meaningful parts to one item per line. Use keyed fields for domain state,
  dependencies, and results (`.agents/preferences.md` §2).
- **No comment unless critical.** No narration, history, section banners, or
  commented-out code. A comment states why, in one or two lines
  (`.agents/preferences.md` §9).
- **Finish the experience.** UI work covers loading, empty, error, disabled,
  success, responsive, keyboard, and reduced-motion states, checked in the
  rendered page (`.agents/preferences.md` §1, §5).
- **Prove it.** Run the checks that match the change and report only proof you
  obtained, including failed and skipped checks (`.agents/general.md` §6–7).
- **No secrets anywhere.** Use placeholders such as `<DATABASE_URL>` in code,
  docs, fixtures, logs, and reports (`.agents/general.md` §8).
- **Git only as asked.** Commit when asked, as atomic Conventional Commits.
  Never push, merge, or deploy without explicit authorization. Run
  `trail check` before committing when the repository has `.trail/`
  (`.agents/general.md` §10).
- **Self-review before "done".** Re-read your whole diff against this checklist
  and any stack checklist below. Fix each miss, then report every item as pass,
  fixed, or not applicable (`.agents/general.md` §12).

### Go Checklist

These rules summarize `.agents/guidelines/haikel-go.md`; open its section when the line
is not enough.

- **Layers.** Route, then HTTP handler, then domain usecase, then repository
  interface, then GORM. Handlers never build repositories, usecases never see
  `echo.Context`, and GORM stays in repositories. Wire dependencies once at
  startup (§1, §4).
- **Layout and names.** Put `dto.go`, `errors.go`, `repository.go`, and
  `usecase.go` in `internal/domains/<domain>/`, with implementations in
  `delivery/http/`, `repository/`, and `usecase/`. Name types `OrderHandler`,
  `OrderUsecase`, and `OrderRepository`, with receivers `h`, `u`, and `r`
  (§1).
- **Three import groups.** Standard library, then module-local, then
  third-party, separated by one blank line. Never merge them into one block
  (§2).
- **Constructors.** Return the domain interface from a keyed, multiline
  literal. Do not validate dependencies or return an error (§2).
- **Declarations.** Name transport types `Dto<Action><Noun>`. Order struct tags
  `json`, then `form` or `query`, then `gorm` or `swaggertype`, then
  `validate`. Declare one field per line, keep status values in one `const`
  block, and never use positional literals for application structs (§2).
- **Errors.** Wrap with the operation, such as
  `fmt.Errorf("lock order: %w", err)`, never "failed to ...". Never return
  `err.Error()` to a client. Match missing rows with
  `errors.Is(err, gorm.ErrRecordNotFound)` (§3–4).
- **Data safety.** Query through `r.Conn.WithContext(ctx)`, keep money in
  integer units, and never interpolate request values into SQL identifiers
  (§4–5).
- **API docs.** Document every HTTP service with swaggo: a godoc block on each
  handler, general annotations above `main`, and a committed `docs/` from
  `go tool swag init -g cmd/app/main.go -o docs --parseDependency`. Never
  hand-edit `docs/` or pass `--useStructName`. Write `// @Summary List orders`
  with one space after each tag; never align annotations or run `swag fmt`
  (§3).
- **Verify.** Run `golangci-lint fmt --diff ./...`, `golangci-lint run ./...`,
  `go vet ./...`, `go test ./...`, `go build` of the entrypoint, and
  `git diff --check` (§8).

### Context profiles

- **Repository setup, documentation, planning, CI, or process:** `.agents/harness.md`.
- **Go language, package, or service work:** `.agents/guidelines/go.md` and `.agents/guidelines/haikel-go.md`.
- **Container, Compose, delivery, or runtime work:** `.agents/guidelines/docker.md`; add an application profile only when its build or runtime behavior also changes.
- **Cross-cutting work:** use the union of only the affected profiles and state why each additional document is needed.
<!-- AI-GUIDELINES:END -->
