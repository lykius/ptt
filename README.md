# ptt — push-to-talk for Ubuntu (X11)

On start, `ptt` remembers the volume of every microphone and sets it to 0.
While you hold the push-to-talk key the volumes are restored; on release they go back to 0.
When `ptt` exits (Ctrl+C, `kill`, logout) the original volumes are restored.

## Dependencies

`ptt` works only in an **X11 session** (not Wayland). Check with `echo $XDG_SESSION_TYPE`,
which should print `x11`. On Ubuntu you can pick "Ubuntu on Xorg" from the gear icon on the login screen.

Build dependencies (Go ≥ 1.22, a C compiler, Xlib and XInput2 headers):

```sh
sudo apt install golang-go build-essential libx11-dev libxi-dev
```

On Ubuntu releases older than 24.04 the packaged Go is too old: use `sudo snap install go --classic`
instead of `golang-go`.

Runtime dependencies (`pactl`, plus the X11 libraries every Ubuntu desktop already has):

```sh
sudo apt install pulseaudio-utils libx11-6 libxi6
```

`pulseaudio-utils` only provides the `pactl` command; it works with PipeWire (the Ubuntu default) and does not
replace it.

## Build & install

```sh
git clone git@github.com:lykius/ptt.git && cd ptt
make                                # builds ./ptt
make install                        # installs to ~/.local/bin
sudo make install PREFIX=/usr/local # or system-wide
```

## Usage

```sh
ptt                    # hold Right Ctrl to talk (default)
ptt --key F12          # any X keysym name (case sensitive)
ptt --key button:9     # mouse button (8/9 are usually the side buttons)
ptt --key keycode:105  # raw X keycode
ptt --detect           # press a key or button, prints the --key value for it
ptt -v                 # log every press/release
ptt --restore          # put back volumes saved by a run that crashed
```

The key is only observed, not grabbed: other applications still receive it.

## Details

- Volume changes you make while muted (or while talking) become the new talking volume.
- Mics plugged in after start are picked up within a second.
- Saved volumes live in `~/.local/state/ptt/volumes.json` while `ptt` runs. If `ptt` is
  killed with `SIGKILL` or crashes, the next `ptt` (or `ptt --restore`) uses that file, so the
  real volumes are never lost.
- Only one instance can run at a time.

## Start on login

```sh
mkdir -p ~/.config/autostart
cat > ~/.config/autostart/ptt.desktop <<EOF
[Desktop Entry]
Type=Application
Name=Push to talk
Exec=$HOME/.local/bin/ptt --key Control_R
X-GNOME-Autostart-enabled=true
EOF
```
