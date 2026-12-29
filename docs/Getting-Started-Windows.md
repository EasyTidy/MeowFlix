# Getting Started Guide (Windows)

First time using MeowFlix? Follow this guide step by step — **no command line required**, just double-click.

> Fresh desktop install: launch → Quick casting → Play On. You need an external player, but no library, TMDB setup or manual configuration.

---

## Prerequisites

| You'll Need | Details |
|---|---|
| A Windows PC | The one you normally watch videos on |
| Emby or Jellyfin server URL | Something like `http://192.168.1.10:8096` — the same address you open in your browser |
| Server account | Username and password (or a passwordless user). **An API key alone is not sufficient.** |
| A local media player | [mpv](https://mpv.io/installation/) is recommended (fullest feature support). PotPlayer / VLC / MPC-HC also work |

---

## Step 1: Download & Extract

1. Go to the project's **Releases** page and download `meowflix_<version>_windows_amd64.zip`.
   - If your PC uses an ARM processor (e.g., Snapdragon Surface), download `windows_arm64` instead. The vast majority of users should pick **amd64**.
2. **Right-click → Extract All**, and extract to a permanent folder, e.g. `C:\meowflix`.

> ⚠️ **Do not double-click and run directly from inside the zip file.** Windows extracts files to a temporary folder,
> your configuration will be lost, and you may run into errors. Always extract first.

## Step 2: Launch and connect

1. Double-click `meowflix.exe`. If you already have a configuration or skipped setup, open **Settings → Quick casting**.
2. Click **Discover servers** and choose a server, or enter its address, username and password. Passwordless users can connect directly. Click **Enable casting**.
3. Check the casting player. Fresh installs try mpv → VLC → MPC-HC → PotPlayer. If none is available, select a driver and executable or install a player and scan again. Existing users can enable Auto in Settings → Playback.

Choose **Use local library only** to manage folders instead. **Set up later** prevents the guide opening automatically next time.

## Step 3: Cast from the web client

Wait for the casting connection, click **Open web client** and sign in with the same account. Click **Play On**, pick the device shown in the guide and play a video. The launch message confirms the player started; verify the picture in the player. PotPlayer does not report progress or support remote pause or seeking.

## Advanced (optional): Manual setup and background startup

The scripts below apply only to archives that include them. Do not run the first-time script after Quick casting.

### Manual configuration: `1-首次设置.bat`

This script does two things:

1. Copies `meowflix.example.yaml` to `meowflix.yaml` (your actual config file). The template ships with Emby casting disabled, so it starts cleanly before you fill anything in.
2. Opens it in Notepad for you to edit.

> If you double-click `meowflix.exe` directly, the first launch also generates an equivalent `meowflix.yaml` automatically and opens the desktop window; then fill in Settings → Server.

### To Enable Casting, Change These 4 Settings

In the Notepad window, find the `server:` section near the top:

```yaml
server:
  enabled: false                          # ← Turn this to true after filling in the address and account
  type: emby                              # Change to jellyfin if using Jellyfin
  address: ""                             # ← Replace with your server address
  username: ""                            # ← Replace with your username
  password: ""                            # ← Put your password inside the quotes
```

After editing, it should look something like:

```yaml
server:
  enabled: true
  type: emby
  address: http://192.168.1.10:8096
  username: rick
  password: "my-password"
```

If you only want the local library for now, leave `enabled: false` as it is.

**Important notes:**

- The address **must start with `http://` or `https://`** and should not end with a `/`.
- Put your password between the two double-quotes `"`. If it contains special characters, the quotes are required.
- YAML is **indentation-sensitive**: do not change the leading spaces, and keep a single space after each colon.
- If your server uses a self-signed HTTPS certificate (browser shows "Not Secure"), change `skip_tls_verify: false` to `true`.

### Also Change: Player Executable Path

Scroll down to the `players:` section:

```yaml
players:
  cast: auto
  default: builtin                        # Default player (built-in)
  exe:
    mpv: C:\Green\mpv\mpv.exe             # ← Change to the actual path of mpv.exe on your PC
    potplayer: C:\Program Files\DAUM\PotPlayer\PotPlayerMini64.exe
    vlc: C:\Green\vlc\vlc.exe
    mpc-hc: C:\Program Files\MPC-HC\mpc-hc64.exe
```

- **Only fill in the player you actually have installed.** Remove unused sample paths.
- To find a player's path: Start Menu → right-click the player → More → Open file location →
  right-click the shortcut → Properties → the "Target" field is the full path.
- If mpv is in your system PATH, you can leave the `mpv:` line empty.

**Remember to press Ctrl+S to save, then close Notepad.**

---

### Foreground run: `2-启动.bat`

A black console window will open and print logs similar to:

```
level=INFO msg="MeowFlix starting" server_type=emby device_name="MeowFlix (MY-PC)"
level=INFO msg=authenticated device_id=xxxxxxxx
```

If you see **`authenticated`**, it's connected to your server — success!

> **Keep this window open.** Closing it stops the program. For background & auto-start, see Auto-start below.

---

### Auto-start on login

Don't want to manually double-click every time? Double-click **`3-开机自启-安装.bat`**.

Once installed:

- The program will run automatically in the background on next login — **no black window**.
- No administrator privileges required.
- To remove it, double-click `3-开机自启-卸载.bat`.

> Since the console is hidden, check `meowflix.log` in the program folder if something goes wrong.
> File logging (`log.file`) is enabled by default in the config template.

---

## Troubleshooting

### `.bat` window flashes and disappears instantly

Normally the script pauses before closing. If it doesn't:

1. Make sure you've **extracted** the zip (not running from inside it).
2. Hold <kbd>Shift</kbd> and right-click in the folder → "Open PowerShell window here",
   then type `.\2-启动.bat` and press Enter — this way errors won't disappear.

### Error: `load config: read config "...meowflix.yaml": The system cannot find the file specified`

You haven't run `1-首次设置.bat` yet, or the config file name is wrong.
The file must be called **`meowflix.yaml`** and placed in the **same folder** as `meowflix.exe`.
Double-clicking `meowflix.exe` also generates this file automatically on first launch now.

> Tip: Windows hides file extensions by default. What looks like `meowflix.yaml` might actually be `meowflix.yaml.txt`.
> In File Explorer, go to the "View" tab and check "File name extensions" to verify.

### Error: `invalid config ...: server.address must start with http:// or https://`

You forgot the `http://` prefix. Change it to something like `http://192.168.1.10:8096`.

### Error: `invalid config ...: provide server.api_key, or both server.username and server.password`

Username or password is empty. Fill in both — the password goes inside double-quotes.

### Error: `parse config ...: yaml: ...`

The YAML syntax got broken — usually from **tampering with indentation** or **using Chinese colons/quotes**.
Easiest fix: delete `meowflix.yaml`, double-click `1-首次设置.bat` again to start from the template,
and this time only change the values after each colon.

### Error: `authenticate: ...` / 401

Wrong username/password, or the address doesn't point to the right server.
Open the configured address in a browser and confirm you can log in with those credentials.

### My PC doesn't appear in the casting list on the web UI

Check in order:

1. Check both sign-in and connection readiness in Settings → Quick casting.
2. **Is the web UI logged into the same account as the config file?** Different accounts can't see each other's cast targets.
3. Did you only put `api_key` without username and password? API Key alone cannot register as a cast target.
4. Refresh the web page (F5).

### Cast works but the player doesn't launch

Rescan in Quick casting. Verify the path under `players.exe` actually exists —
copy it into the File Explorer address bar and press Enter; it should launch the player.

### Pausing/seeking on the web UI doesn't control the player

Remote control capabilities vary by player:

| Player | Remote Control Support |
|---|---|
| **mpv** | Full support (pause, seek, volume, subtitle/audio track switching, auto-next) — **Recommended** |
| VLC | Mostly supported |
| MPC-HC | Mostly supported; must first enable the Web UI in MPC's Options |
| PotPlayer | **Start/stop only** — no remote control from web UI |

Use mpv for the best experience.

### Video stutters / goes through server relay

MeowFlix picks the playback path in this order: **locally mounted drive → cloud drive direct link → server HTTP stream**.
If your media is on a NAS and you've mapped it as a network drive locally, configure `playback.path_maps`
to map the server path to your local drive — the player will read directly from disk, bypassing network relay:

```yaml
playback:
  path_maps:
    - src: /mnt/disk1          # Path prefix on the server
      dst: E:\                 # Corresponding drive letter on your PC
```

If using openlist / AList for cloud drives, see the comments in the `openlist:` section of `meowflix.yaml`.

---

## Want to Go Further?

- Local library & media sources: Settings → Libraries / Media Sources (local folders, WebDAV, OpenList, SMB); fill a TMDB key in Settings → Scraping to match metadata and write NFO/artwork.
- Built-in player & cinema mode: choose "Built-in player" in Settings → Players; enable Settings → Playback → Cinema mode for random trailers/featurettes before the feature.
- Private library: Settings → Private library; enable, then set a password or Windows Hello (off by default).
- AI access: Settings → AI Access for MCP / CLI, stream links and the watch log (off by default; private items are never visible to AI; adult items are hidden from AI by default).
- Full config reference: read `meowflix.example.yaml` — every option has inline comments.
- Windows Service (runs without login, requires admin), Linux / macOS auto-start, or embedding as a shared library:
  see the [README](../README.md).
- CLI options: `meowflix.exe -version`, `meowflix.exe -config custom-path.yaml`.
