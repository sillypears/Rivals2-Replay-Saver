# Rivals 2 Replay Saver

A small desktop app for Windows and Linux that copies every finished Rivals 2 replay (`.rpl`) to a shared folder as soon as the game writes it (in progress files are written as replay.tmp), sorted into a folder per station. It is expected to just sit in the system tray and scan. 

Built for venues and events with many setups: point every station at the same network share (say `Z:\replays`) and each one's replays land in a folder named after that station, with the game's original file names:

```
Z:\replays\station1\2026-12-08_11-14-10-375-Player1(Lox)-Player2(Bur)-Game1.rpl
Z:\replays\station2\2026-12-08_11-15-02-118-Player1(Oly)-Player2(Zet)-Game1.rpl
```

Players can find their games by station and by when they played: the filename starts with the match's date and time, and each copy keeps the original file's modified time (when the game finished saving it).

Local matches are named `Player1(...)`/`Player2(...)` by the game, and the replay file itself does not record player tags, so the app cannot add them. I may make a request to have local versus mode tags (or maybe just event builds) add tag to the file name so it is significantly easier to find for players.

## In the game

Turn on the Rivals 2 setting that saves every replay automatically. This app only copies what the game saves and has no way to update this externally to the game as far as I know.

## Using it

Download the latest build from the [Releases](../../releases) page. It is a single file with nothing to install.

- **Windows:** `rivals2-replay-saver-windows-amd64.exe`
- **Linux:** `rivals2-replay-saver-linux-amd64` (`chmod +x` it first)

Set the folder to copy to, press **Start watching**, and leave it running. Closing the window keeps it  running in the system tray; right-click the tray icon to quit.

- Replays are **copied**, never moved or deleted.
- The copy-to folder is created if it does not exist.
- The replay folder is checked every minute, and a replay is copied once it has stopped changing for 2 minutes (both adjustable, see `poll_interval` and `settle_time` below). The game's in-progress `replay.tmp` is ignored. If the game changes a replay after it was copied, the copy is updated.
- If the network share is unavailable, the copy is retried until it works.
- Replays already copied (same name and size at the destination) are skipped, so restarting the app never makes duplicates.

## For organizers: one config for every station

On first run the program creates a `config.ini` next to itself, filled with the defaults and an explanation of each setting. Edit it (or set things up in the window, which saves to the same file), then copy the program and `config.ini` together to every station. See also [`config.example.ini`](config.example.ini):

```ini
station =                 ; folder name; blank = this computer's host name
replay_folder =           ; blank = the game's default folder
copy_to = Z:\replays      ; replays go to Z:\replays\<station>\
copy_existing = false     ; also copy replays already in the folder at start
auto_start = true         ; start watching on launch
start_in_tray = true      ; launch hidden in the tray
web_server = false        ; true = host the replay web page, don't copy
web_port = 8080
tsh_theme =               ; blank = the tsh-theme folder next to the program
cors_origins = https://sandberts.space   ; sites allowed to use the replay list
poll_interval =           ; seconds between folder checks; blank = 60
settle_time =             ; seconds a replay must be unchanged before copying; blank = 120
```

Leave `station` and `replay_folder` blank and the same file works on every station. `%NAME%` in a value is replaced by the environment variable `NAME`. Changes made in the window are saved back to the same file.

If the program's folder cannot be written to (e.g. Program Files), settings go to `%APPDATA%\Rivals2ReplaySaver\config.ini` (Windows) or `~/.config/Rivals2ReplaySaver/config.ini` (Linux) instead. The first line of the Activity log shows which file is in use.

To launch at login on Windows, put a shortcut to the program in the folder that opens with **Win+R → `shell:startup`**.

Default replay folders:

- **Windows:** `%LOCALAPPDATA%\Rivals2\Saved\Replays`
- **Linux (Steam/Proton):** `~/.local/share/Steam/steamapps/compatdata/2217000/pfx/drive_c/users/steamuser/AppData/Local/Rivals2/Saved/Replays`

## Replay web page (central machine)

One machine (for example the organizer's PC, which needs no copy of the game)
can host a web page listing every station's replays, newest first, with
search, a filter per station, a download button, and a copy-link button for
pasting a replay's direct link into another tool. It works on phones, so
players can grab their replays over the venue Wi-Fi.

That machine runs in **web server mode** instead of as a station: it does not
watch or copy anything, it only serves the copy-to folder. Turn it on with
either

- `web_server = true` in that machine's `config.ini`, or
- the same `config.ini` as the stations, starting the program with `--server`
  (e.g. in a shortcut: `rivals2-replay-saver-windows-amd64.exe --server`).

It is off by default, so stations never serve anything. The window shows the
page's address (e.g. `http://192.168.1.20:8080`), and the activity log records
each download. The port is `web_port` (default 8080). Windows asks once whether
to allow it through the firewall: allow it on private networks.

The page is read-only: it serves only `.rpl` files inside the replays folder.

Other websites can use the replay list (`/api/replays`, JSON) and download
replays from their own pages if they are listed in `cors_origins` (default
`https://sandberts.space`; comma-separated, `*` for any site). Note that
browsers block an `https://` site from fetching a plain `http://` address
(mixed content) unless the browser grants local-network access, so for
reliable use from an `https://` site, put this server behind HTTPS.

Note for anyone with the link: the page has no login. Anyone who can reach it
can list and download replays, so only expose it on networks you're happy
with.

### Theming the page with TournamentStreamHelper

Drop your [TournamentStreamHelper](https://github.com/joaorb64/TournamentStreamHelper)
files into the `tsh-theme` folder next to the program (created the first time
web server mode starts) and the page picks them up, no restart needed:

- your whole TSH folder, just its `layout` folder, or only `main.css`,
  `logo.png`, `settings.json` and `fonts/`
- colors and fonts come from the variables in `main.css` (`--bg-color`,
  `--text-color`, `--p1-score-bg-color`, `--p2-score-bg-color`, `--font`,
  `--border-radius`); player 1 and player 2 badges use the P1/P2 colors
- `logo.png` replaces the page's logo
- with `"automatic_theme": true` in `settings.json`, colors come from the logo
- if TSH's `out` folder is there too, the page title shows the tournament name

To use a live TSH install instead, set `tsh_theme` to its folder.

## What it is

### Client

This runs on each station to collect logs and move them. Currently the watcher polling time is defaulting to 60 second polling and 120 second settling is how long to wait until a given file has changed, for example when replay.tmp exists.

![Client 01](docs/client01.png) ![Client 02](docs/client02.png)

![Server 01](docs/server01.png) ![Server 02](docs/server02.png)

![Web 02](docs/we02b.png)

## Running from source

From the project folder (the first run compiles the GUI toolkit and takes a
minute or two; later runs are quick):

```sh
go run .            # station mode
go run . --server   # web server mode
```

Use `go run .`, not `go run main.go`: the program is split across several
files. When started with `go run`, `config.ini` and `tsh-theme/` are kept in
the folder you run it from (they are gitignored), since `go run` builds into a
temporary folder.

## Building

**Note**: This generally shouldn't be needed unless you are making a change to the way the app itself works, as each git psuh rebuilds the app and pushes it as a release.

Go and a C compiler are needed (the GUI toolkit, [Fyne](https://fyne.io), uses
OpenGL).

```sh
./build.sh            # run tests, then build both into dist/
./build.sh linux      # only Linux
./build.sh windows    # only the Windows .exe (cross-compiled)
SKIP_TESTS=1 ./build.sh
```

Output: `dist/rivals2-replay-saver-linux-amd64`, `dist/rivals2-replay-saver-windows-amd64.exe` and `dist/config.example.ini`.

Dependencies:

- Arch: `sudo pacman -S go gcc mingw-w64-gcc`
- Debian/Ubuntu: `sudo apt install golang gcc libgl1-mesa-dev xorg-dev libxkbcommon-dev gcc-mingw-w64-x86-64`

Every push to `main` builds both binaries and publishes a GitHub release
(`.github/workflows/release.yml`).

To re-render UI screenshots after changing the layout:
`SCREENSHOT_DIR=/some/dir go test -run TestScreenshot .`
