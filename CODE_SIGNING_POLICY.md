# Downloads, code signing and privacy

The uploader is **not code-signed**. Windows shows "Windows protected your PC" on first launch:
click **More info** → **Run anyway** (see the README).

## How to check a download

Every release binary is built by [GitHub Actions](.github/workflows/release.yml) from a tagged
commit of this repository (`v*.*.*` tags), and nothing else is published. Each release also
carries `SHA256SUMS.txt`, the SHA-256 of every binary, made by the same build. To check a
Windows download:

```powershell
Get-FileHash .\voidscout-uploader-windows-amd64.exe -Algorithm SHA256
```

The hash must match the line for that file in the release's `SHA256SUMS.txt`. You can also
build it yourself from the source (README, "Build from source").

## Team roles

- Committers, reviewers and release approvers: [bughatti](https://github.com/bughatti), the
  repository owner. Every release is started by the owner pushing a version tag.

## Privacy

The uploader only talks to two places:

1. **api.voidscout.io**:
   - while uploads are turned on in the VoidScout addon ("Allow uploads" in its consent
     dialog; switching to local-only stops them): fight summaries and player profiles the
     addon recorded in its saved data, and the World of Warcraft combat log cut into one
     piece per boss fight (and per Mythic+ trash section), so the fights can be scored.
     With the addon's optional damage-sim sharing on, the same uploads are marked for the
     damage simulator, which stores players under anonymous IDs;
   - WoW Forever fights, only while uploads are turned on in WoW Forever's own VoidScout;
   - WoW Forever battlegrounds, only for characters ticked "Share my battlegrounds on
     voidscout.io" in VoidHonor: each match (map, won or lost, minutes, Rank Points, Honor,
     honorable kills, level) and the player's own totals read from their combat log on the PC
     (damage, healing, damage taken, killing blows, deaths, top damage spells). The log itself
     and other players' names or numbers are not sent. Unticking it sends a deletion request;
   - WoW Forever battleground names, only for characters ticked "Share names of players in my
     battlegrounds" in VoidHonor: the Name-Surname of players the combat log saw while that
     character was inside each of its battlegrounds, with the character's name and the PC's
     random key. Nothing about the matches; the site doesn't keep who sent which name;
   - a deletion request, when the player chooses "Delete + go local" in the addon. This is
     sent even with uploads off, since it is the opt-out.

   Fights recorded by the separate VoidRaidTools Reader addon are uploaded under that
   addon's own consent.
2. **api.github.com / github.com**, to check this repository for a newer release on launch
   and download it. Start the uploader with `-no-update` to turn this off.

It sends nothing else and runs no other network connections. Full details:
[voidscout.io/privacy](https://voidscout.io/privacy).

## Contact

support@voidscout.io
