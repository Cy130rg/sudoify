# Installing sudoify

For Linux, on amd64 (most PCs) or arm64, and for Macs with Apple silicon. Intel
Macs aren't supported. Choose one way; each block below is complete:

- [Homebrew](#homebrew), on Linux or a Mac
- [Debian and Ubuntu](#debian-and-ubuntu), with `apt`
- [Without root](#without-root), on a Mac or any Linux that has `bash`

With two ways at once, the copy that comes first in your `PATH` runs. To change
to another way, remove the first one, install the other, then correct the place
of the page in your AI's instructions file; the README lists it for each way.

sudoify never checks for updates and makes no network calls; only `--host` starts
`ssh`.

## Homebrew

Install:

```sh
brew install cy130rg/tap/sudoify
```

The first time, Homebrew asks whether to trust this formula; answer `y`.

Update:

```sh
brew upgrade sudoify
```

Remove:

```sh
brew uninstall sudoify
```

## Debian and Ubuntu

Install, with `arm64` in place of `amd64` if that is your machine:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/sudoify_amd64.deb
sudo apt install ./sudoify_amd64.deb
```

`apt` may end with a notice, "Download is performed unsandboxed as root ...
Permission denied". sudoify is installed all the same: it only means that `apt`'s own
user can't read your home folder.

You can [check the signature](#checking-the-signature) between the two lines.

An update is the same two lines again.

Remove:

```sh
sudo apt remove sudoify
```

## Without root

Look up the newest version on the
[release page](https://github.com/Cy130rg/sudoify/releases/latest). In the
commands, write it for `vX.Y.Z`, and `amd64` or `arm64` for `ARCH`. On a Mac, write
`darwin-arm64` for `linux-ARCH`, and download with `curl` as shown: macOS may block a
file that comes from the browser.

Download:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/download/vX.Y.Z/sudoify-vX.Y.Z-linux-ARCH.tar.gz
```

[Check the signature](#checking-the-signature), then install as your regular user:

```sh
mkdir sudoify-vX.Y.Z
tar -xzf sudoify-vX.Y.Z-linux-ARCH.tar.gz -C sudoify-vX.Y.Z
sh sudoify-vX.Y.Z/install.sh
~/.local/bin/sudoify --version
```

If `~/.local/bin` is not in your `PATH`, `install.sh` says so. It never edits
your shell's startup files; add this line yourself:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

An update is the same steps with the new version. The old one stays, so you can
go back. List what is installed, then switch:

```sh
ls ~/.local/lib/sudoify
sh ~/.local/lib/sudoify/current/install.sh --use vX.Y.Z
```

Remove, all versions at once:

```sh
rm -f ~/.local/bin/sudoify
rm -rf ~/.local/lib/sudoify
```

`install.sh` puts each version into `~/.local/lib/sudoify/VERSION/`. The links
`current` and `docs` beside it and `~/.local/bin/sudoify` lead to the version in
use. It refuses to run as root, and to replace a `~/.local/bin/sudoify` or
`~/.local/lib/sudoify/docs` that is not its own link.

## Checking the signature

For the package and the archive. It needs `ssh-keygen` from OpenSSH 8.2 or newer
and, on Linux, GNU `sha256sum` (on Alpine, the package `coreutils`). Work in the folder with
your download.

The first time only, get the file with our public keys, and keep it:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/sudoify-signers
```

For later updates put the file you kept into that folder. A fresh one from the
download site would undo the check.

Every time, get the list of checksums and its signature, then check:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/SHA256SUMS
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/SHA256SUMS.sig
ssh-keygen -Y verify -f sudoify-signers -I sudoify -n sudoify-release -s SHA256SUMS.sig < SHA256SUMS && sha256sum -c --ignore-missing SHA256SUMS
```

It must say `Good "sudoify-release" signature`, then the name of your download
with `OK`. If it says anything else, don't install.

On a Mac the last command is this one, with your version for `vX.Y.Z`:

```sh
ssh-keygen -Y verify -f sudoify-signers -I sudoify -n sudoify-release -s SHA256SUMS.sig < SHA256SUMS && grep ' sudoify-vX.Y.Z-darwin-arm64.tar.gz$' SHA256SUMS | shasum -a 256 -c
```

This proves that a release comes from the same people as the first one, not who
they are.

## Your settings and waiting lists

Updating and removing leave them alone. To erase them too:

```sh
rm -rf ~/.config/sudoify ~/.local/state/sudoify
```

## Next

Add the [lines for your AI](../README.md#install) to its instructions file, then
read [the guide](guide.md).
