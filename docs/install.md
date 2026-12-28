# Installing sudoify

Install `sudoify` with Homebrew or apt below; the way without root begins at
"1. Download". It never checks for updates or makes network calls.

Replace `vX.Y.Z` with the release tag you are installing and `ARCH` with
`amd64` or `arm64`.

## Homebrew

Install:

```sh
brew install cy130rg/tap/sudoify
```

Update:

```sh
brew upgrade sudoify
```

Remove:

```sh
brew uninstall sudoify
```

## Debian and Ubuntu

Install:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/download/vX.Y.Z/sudoify_ARCH.deb
sudo apt install ./sudoify_ARCH.deb
```

An update is the same two lines with the new version.

To check the signature before you install, get `sudoify-signers`, `SHA256SUMS`
and `SHA256SUMS.sig` as in [step 1](#1-download), then do
[step 2](#2-check-the-download) with the package's name in place of the
archive's.

Remove:

```sh
sudo apt remove sudoify
```

Choose one way: with two, the copy that comes first in your `PATH` runs.
To change to another way, remove the first one, then correct the place of the
page in your AI's instructions file; the README lists it for each way.

## 1. Download

### First time only

Download the file `sudoify-signers` from
https://github.com/Cy130rg/sudoify/releases and keep it saved on your computer.
On later updates, reuse this saved file instead of downloading it again
(overwriting it from the download site would undo the check).

```sh
curl -LO https://github.com/Cy130rg/sudoify/releases/download/vX.Y.Z/sudoify-signers
```

### Every time

Download the archive, its checksum list, and the signature from
https://github.com/Cy130rg/sudoify/releases:

```sh
curl -LO https://github.com/Cy130rg/sudoify/releases/download/vX.Y.Z/sudoify-vX.Y.Z-linux-ARCH.tar.gz
curl -LO https://github.com/Cy130rg/sudoify/releases/download/vX.Y.Z/SHA256SUMS
curl -LO https://github.com/Cy130rg/sudoify/releases/download/vX.Y.Z/SHA256SUMS.sig
```

## 2. Check the download

Checking uses your saved `sudoify-signers` file and requires only OpenSSH
(`ssh-keygen`) and `sha256sum`:

```sh
ssh-keygen -Y verify -f sudoify-signers -I sudoify -n sudoify-release -s SHA256SUMS.sig < SHA256SUMS && grep ' sudoify-vX.Y.Z-linux-ARCH.tar.gz$' SHA256SUMS | sha256sum -c
```

The last line must read `sudoify-vX.Y.Z-linux-ARCH.tar.gz: OK`.

This proves that a release comes from the same people as the first one, not who
they are.

Stop if either command fails.

## 3. Install without root

Unpack the verified archive and run `install.sh` as your regular user:

```sh
mkdir sudoify-vX.Y.Z
tar -xzf sudoify-vX.Y.Z-linux-ARCH.tar.gz -C sudoify-vX.Y.Z
sh sudoify-vX.Y.Z/install.sh
~/.local/bin/sudoify --version
```

`install.sh` puts each version in `~/.local/lib/sudoify/VERSION/`, points the
link `~/.local/lib/sudoify/current` at it, points `~/.local/lib/sudoify/docs`
at `current/docs`, and points `~/.local/bin/sudoify` at
`../lib/sudoify/current/sudoify`. Each link is replaced in one step so a
working `sudoify` stays in place.

It refuses to run as root, refuses to replace a `~/.local/bin/sudoify` or
`~/.local/lib/sudoify/docs` that is not its own link, never touches your
settings (`~/.config/sudoify`) or waiting lists (`~/.local/state/sudoify`), and
never edits shell startup files. If `~/.local/bin` is not in your `PATH`, it
prints the line to add yourself:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

## 4. Go back or switch versions

List installed versions:

```sh
ls ~/.local/lib/sudoify
```

Switch to any installed version (older or newer):

```sh
sh ~/.local/lib/sudoify/current/install.sh --use vX.Y.Z
~/.local/bin/sudoify --version
```

## 5. Remove

Remove the program (your settings and waiting lists stay untouched):

```sh
rm -f ~/.local/bin/sudoify
rm -rf ~/.local/lib/sudoify
```

If you also want to erase your settings and waiting lists:

```sh
rm -rf ~/.config/sudoify ~/.local/state/sudoify
```

## Releasing (for maintainers)

Release builds never use a signing key stored in the repository, a worker, or
CI. A person signs each release by hand with a hardware key.

1. CI builds the archives, the Debian packages, and `SHA256SUMS` from the release
   tag using the exact Go version in `go.mod`:

   ```sh
   go run ./scripts/release -version vX.Y.Z -out ./dist
   ```

2. A second independent build elsewhere from the same tag and Go version must
   produce the exact same `SHA256SUMS` bytes.
3. One maintainer signs `SHA256SUMS` by hand with a hardware key:

   ```sh
   ssh-keygen -Y sign -n sudoify-release -f KEY SHA256SUMS
   ```

4. Publish the archives, `sudoify_amd64.deb`, `sudoify_arm64.deb`,
   `SHA256SUMS`, `SHA256SUMS.sig`, and `sudoify-signers` to
   https://github.com/Cy130rg/sudoify/releases.

### When a signing key is lost

Remove the lost key from the file `sudoify-signers`. Another key still in
`sudoify-signers` signs a note stating which key was removed and why, so users
can verify the update before trusting future releases.
