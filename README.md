<p align="center">
  <img src="resources/icon.png" width="128" height="128" alt="Tunely icon">
</p>
<h2 align="center">Tunely</h2>
<p align="center">A lightweight SSH tunnel manager built with Go and MyGo's native UI.</p>
<p align="center"><a href="https://mengdu.github.io/tunely/">Website</a> · <a href="https://github.com/mengdu/tunely/releases">Downloads</a></p>

<p align="center">
  <img src="./preview-light.png" width="49%" alt="Dark preview">
  <img src="./preview.png" width="49%" alt="Dark preview">
</p>

## Features

- Manage multiple SSH servers and toggle each forward independently.
- Local and remote TCP forwarding, plus dynamic SOCKS5 forwarding.
- Password, private key, and private key + password authentication.
- Host key verification, connection testing, keepalives, and automatic reconnection.
- Optional SOCKS5 proxy for SSH connections.
- Traffic totals, blinking activity indicators, and optional menu bar speeds.
- Drag to reorder servers and forwards; choose light, dark, or system theme.

## Download

Download from [GitHub Releases](https://github.com/mengdu/tunely/releases/latest). All three platforms have x64 (`amd64`) and ARM64 builds.

| Platform | Install |
| --- | --- |
| macOS | Open the `.dmg` and drag Tunely to Applications. Choose ARM64 for Apple Silicon or amd64 for Intel. |
| Windows | Run the `tunely-setup-…exe` installer. |
| Linux | Install the `.deb` or `.rpm`, or use the `.tar.gz` archive with `install.sh`. Requires GTK 3, Ayatana AppIndicator, and a desktop with system tray support. |

## Usage

1. Click **Add server** and enter your SSH connection details.
2. Add a forward and choose its type:
   - **Local:** listen on your computer and reach a target through the SSH server.
   - **Remote:** listen on the SSH server and reach a target from your computer.
   - **Dynamic:** run a local SOCKS5 proxy through the SSH server.
3. Enable the forward and verify the host fingerprint when prompted.

Use the menu bar icon on macOS or the system tray on Windows and Linux to manage connections and forwards while the window is hidden.

Choose **Tunely → Check for Updates…** below About, or use the same item in the menu bar icon's menu. Release builds also check automatically and offer to download, install, and relaunch into a newer version.

## Development

Requires Go 1.27.4 or later. MyGo builds for the current platform by default. Windows installers built on Linux need NSIS (`sudo apt-get install nsis`); macOS disk images need a Mac.

```sh
go tool mygo dev     # Run with live reload
go tool mygo build   # Build into dist/
```

Checks:

```sh
go tool mygo vet .
CGO_ENABLED=0 go test ./...
```

## Releases

GitHub Actions runs checks on macOS, Windows, and Linux for branch pushes and pull requests. Pushing a `v*` tag runs the same checks, creates a **draft release**, then builds and uploads all six platform/architecture combinations using MyGo's `-upload` command: macOS DMGs, Windows installers, Linux archives and packages, signed update archives, manifests, install scripts, and checksums. Platform jobs run sequentially so uploads preserve the shared `SHA256SUMS` asset.

One-time setup: add the private key matching `updates.publicKey` in `mygo.json` as a repository secret:

```sh
gh secret set MYGO_UPDATER_PRIVATE_KEY --repo mengdu/tunely < /path/to/mygo-update.key
```

If setting up a new update key pair, run `go tool mygo keygen` and copy the generated public key into `updates.publicKey`. Keep the private key outside Git; retain the same key pair for future releases.

To release:

1. Update `version` in `mygo.json` and add the matching version section to [CHANGELOG.md](CHANGELOG.md).
2. Commit and push the changes, then push a matching tag:

   ```sh
   git tag v0.1.0
   git push origin v0.1.0
   ```

3. Wait for all platform jobs in the **Release** workflow to finish, review its assets, then publish the draft on GitHub. Mark versions such as `v0.2.0-beta.1` as prereleases.

Failed jobs can be rerun to replace assets in the same draft. Published releases require a new version.

Update archive signatures use the MyGo key above. macOS code signing currently uses ad hoc signing; distribution with Apple notarization requires a Developer ID certificate and notary credentials. See [MyGo's signing setup](https://github.com/egoist/mygo/blob/v0.11.1/docs/github-actions.md#signing-and-notarizing-macos-apps).

## Website

The static site lives in `website/`. Preview it with `python3 -m http.server 8000 --directory website`.

Download menus match the visitor's operating system and architecture when available. Both architectures remain available when the browser cannot identify the chip; all platforms can be selected manually.

Changes to `website/` on `main` are published to the `gh-pages` branch by GitHub Actions. After the first run, set **Settings → Pages → Deploy from a branch → gh-pages → / (root)**. The site will be available at <https://mengdu.github.io/tunely/>. The workflow also supports manual runs from `main`.

## Data

Settings, trusted host keys, and logs are stored in `~/.tunely/`. Development mode uses `tmp/.tunely/` instead.

Passwords and private key passphrases stay in memory and are not saved to the configuration. Servers start disconnected when the app launches.

## License

[MIT](LICENSE)
