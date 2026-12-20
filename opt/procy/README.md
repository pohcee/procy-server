# The pinned `procy`

`VERSION` names the procy-cli release whose Go program, `procy`, every procy-server release ships beside the
`rport` client: in the client archives (`rport_*` and the same bytes as `procy_*`), the deb and rpm packages
(`/usr/bin/procy`) and the MSI (`C:\Program Files\rport\procy.exe`, in the machine `PATH`).

- `.github/scripts/fetch-procy.sh OUTDIR` downloads that release's `procy` for each target and checks every file
  against `checksums.txt` here, not the release's own: files changed in a release later don't get in. GoReleaser runs it before the build (into `dist-procy/`); the MSI build
  runs it for Windows only.
- Releases of procy-cli up to 1.6.0 have `procy` only for Linux amd64 and arm64 and Windows amd64 (as
  `procy-drive-linux-*` and `procy-windows-amd64.exe`); the other targets then get archives without `procy`.
  From the release that has `procy-<os>-<arch>` names, every target in the script's list must be there.
- A procy-cli release doesn't make a server release. **Before tagging each server release**, move the pin to the
  latest procy-cli release and commit it (`VERSION` and `checksums.txt`) with the release:

  ```
  opt/procy/bump.sh          # or: opt/procy/bump.sh 1.7.0
  ```

  The release workflow says in its log when the pin is behind the latest procy-cli release; it doesn't fail.
