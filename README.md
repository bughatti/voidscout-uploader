# VoidScout Uploader

Companion app for the [VoidScout](https://voidscout.io) WoW addon. WoW addons can't make web requests, so the uploader watches the addon's saved data and your combat log, and uploads the fights you've chosen to share to api.voidscout.io.

**Single binary. ~6 MB. Zero install dependencies.**

## Install

1. **Install the addon** ([CurseForge / GitHub Releases](https://voidscout.io/install))
2. **Download the uploader** for your OS:

| Platform | Download |
|---|---|
| Windows (x64) | [voidscout-uploader-windows-amd64.exe](https://github.com/bughatti/voidscout-uploader/releases/latest/download/voidscout-uploader-windows-amd64.exe) |
| macOS (Intel) | [voidscout-uploader-darwin-amd64](https://github.com/bughatti/voidscout-uploader/releases/latest/download/voidscout-uploader-darwin-amd64) |
| macOS (Apple Silicon) | [voidscout-uploader-darwin-arm64](https://github.com/bughatti/voidscout-uploader/releases/latest/download/voidscout-uploader-darwin-arm64) |
| Linux (x64) | [voidscout-uploader-linux-amd64](https://github.com/bughatti/voidscout-uploader/releases/latest/download/voidscout-uploader-linux-amd64) |

3. **Run it** — double-click on Windows, or `./voidscout-uploader-darwin-*` in terminal on Mac/Linux

The uploader will:
- Auto-detect your WoW SavedVariables and Logs folders
- Watch `VoidScout.lua` for changes (5s polling)
- Upload new fights while uploads are allowed in VoidScout (nothing at all in local-only mode)
- If you also play **WoW Forever**, upload your Forever fights too (only fights, and only if you allowed uploads in Forever's VoidScout). They're kept apart from retail and never count toward retail scores.
- On **WoW Forever**, send the battlegrounds of each character you ticked **Share my battlegrounds on voidscout.io** for in VoidHonor (off until you tick it). Untick it and the uploader asks the site to delete them.
- On **WoW Forever**, for characters you ticked **Share names of players in my battlegrounds** for in VoidHonor (off until you tick it), send the names of the players your combat log saw in that character's battlegrounds, so voidscout.io can look up their public PvP record on Blizzard (WoW Forever has no ladders to find players from).
- Auto-update itself when new versions ship

## What about Windows SmartScreen warning?

First launch on Windows shows "Windows protected your PC". Click **More info** → **Run anyway**. The binary is unsigned (signing costs $200+/yr — we're keeping the project free). After the first run, Windows remembers and won't ask again.

## Options

```
voidscout-uploader.exe [flags]

Flags:
  -api <url>           API base URL (default https://api.voidscout.io)
  -log <path>          Write logs to file (default stderr only)
  -v                   Verbose logging
  -no-update           Skip auto-update check on launch
  -dry-run             Parse + show what would upload, but don't POST
  -once <path>         Parse this SavedVariables file once and exit (testing)
```

## What gets uploaded?

Nothing until you choose **Allow uploads** in VoidScout's consent dialog (right-click the minimap button to change it). Then:
- **Fight summaries** from `VoidScout.lua`: encounter, difficulty, outcome, duration, the roster (player names in the pull) and per-player 8-axis scores (Damage / Interrupts / Dispels / Avoidance / Activity / Survival / Teamwork)
- **Player profiles** the addon recorded (names, realms, classes, gear of players you grouped with or inspected)
- **Your combat log** (`Logs/WoWCombatLog-*.txt`), one piece per boss fight and per Mythic+ trash section, so the fights can be scored
- With **damage-sim sharing** on (optional, off by default): the same combat-log pieces are marked for the voidscout.io damage simulator, which stores players under anonymous IDs

Separately, only for WoW Forever characters you ticked **Share my battlegrounds** for in VoidHonor:
- **Your battlegrounds** from `VoidHonor.lua`: map, won or lost, minutes, Rank Points, Honor, honorable kills, your level
- **Your own totals per match** read from your combat log on your PC: damage (and the part on enemy players), healing, damage taken, killing blows, deaths and your top 5 damage spells. The log itself is not uploaded, and no other player's name or numbers are sent.
- A random key this PC makes once, so only this uploader can add to or delete that character's battlegrounds

Separately, only for WoW Forever characters you ticked **Share names of players in my battlegrounds** for in VoidHonor:
- **The names** (Name-Surname) of the players your combat log saw while that character was inside each of its battlegrounds, both sides, once per match, with that character's name and the same random key (the site takes at most 5,000 names per character a day). Nothing about the match or what anyone did, and the site doesn't keep who sent which name. Anyone can opt out at voidscout.io/opt-out.

**Not uploaded:** chat messages, account credentials, bags, or any other files. Switching VoidScout to local-only stops all uploads.

## Privacy

VoidScout follows the same opt-out model as RaiderIO and WarcraftLogs — character names are public (pseudonymous WoW identifiers), with an opt-out mechanism at voidscout.io for any player who wants their data removed. "Delete + go local" in the addon sends that request for you.

See the [privacy policy](https://voidscout.io/privacy) for full details, and [CODE_SIGNING_POLICY.md](CODE_SIGNING_POLICY.md) for exactly what the uploader connects to. Questions: support@voidscout.io

## How it auto-updates

On launch, the binary queries GitHub Releases API for the latest tag. If newer than the running version, it downloads the new binary, atomically replaces itself, and logs a "please restart" message. Next time you run it, you're on the new version.

No telemetry. No background phone-home. Just a single GitHub API call at startup.

## Build from source

```bash
git clone https://github.com/bughatti/voidscout-uploader
cd voidscout-uploader
go build .
```

Requires Go 1.22+.

## License

MIT
