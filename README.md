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
- A replay is copied once it has stopped changing for a few seconds. The game's in-progress `replay.tmp` is ignored. If the game changes a replay after it was copied, the copy is updated.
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
```

Leave `station` and `replay_folder` blank and the same file works on every station. `%NAME%` in a value is replaced by the environment variable `NAME`. Changes made in the window are saved back to the same file.

If the program's folder cannot be written to (e.g. Program Files), settings go to `%APPDATA%\Rivals2ReplaySaver\config.ini` (Windows) or `~/.config/Rivals2ReplaySaver/config.ini` (Linux) instead. The first line of the Activity log shows which file is in use.

To launch at login on Windows, put a shortcut to the program in the folder that opens with **Win+R → `shell:startup`**.

Default replay folders:

- **Windows:** `%LOCALAPPDATA%\Rivals2\Saved\Replays`
- **Linux (Steam/Proton):** `~/.local/share/Steam/steamapps/compatdata/2217000/pfx/drive_c/users/steamuser/AppData/Local/Rivals2/Saved/Replays`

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

Every push to `master` builds both binaries and publishes a GitHub release
(`.github/workflows/release.yml`).

To re-render UI screenshots after changing the layout:
`SCREENSHOT_DIR=/some/dir go test -run TestScreenshot .`
