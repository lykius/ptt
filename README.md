# ptt — push-to-talk for Ubuntu (X11)

On start, `ptt` remembers the volume of every microphone and sets it to 0.
While you hold the push-to-talk key the volumes are restored; on release they go back to 0.
When `ptt` exits (Ctrl+C, `kill`, logout) the original volumes are restored.

## Build & install

Requires Go, `libx11-dev` and `libxi-dev`. At runtime it needs `pactl` (PulseAudio or PipeWire) and an X11 session.

```sh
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
