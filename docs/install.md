# Installing sudoify

sudoify runs on Linux, on amd64 (most PCs) or arm64, and on Macs with Apple
silicon. Intel Macs aren't supported. Choose one way to install it. Each section
below has everything you need for that way:

- [Homebrew](#homebrew), on Linux or a Mac
- [Debian and Ubuntu](#debian-and-ubuntu), with `apt`
- [Without root](#without-root), on a Mac or any Linux that has `bash`

If you install it in two ways at once, the copy that comes first in your `PATH`
is the one that runs. To change from one way to another, remove the old copy and
install the new one. Then correct the path to the page for your AI in its
instructions file. The README lists that path for each way of installing.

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

To install, run these two lines. If your machine is arm64, write `arm64` in place of
`amd64`.

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/sudoify_amd64.deb
sudo apt install ./sudoify_amd64.deb
```

`apt` may end with a notice, "Download is performed unsandboxed as root ...
Permission denied". sudoify is installed all the same. The notice only means that
`apt`'s own user can't read your home folder.

If you want to [check the signature](#checking-the-signature), do it between the
two lines.

To update, run the same two lines again.

Remove:

```sh
sudo apt remove sudoify
```

## Without root

Look up the newest version on the
[release page](https://github.com/Cy130rg/sudoify/releases/latest). In the
commands below, write that version in place of `vX.Y.Z`, and `amd64` or `arm64` in
place of `ARCH`. On a Mac, write `darwin-arm64` in place of `linux-ARCH`, and
download with `curl` as shown, because macOS may block a file that you downloaded
with the browser.

First, download the archive:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/download/vX.Y.Z/sudoify-vX.Y.Z-linux-ARCH.tar.gz
```

[Check the signature](#checking-the-signature). Then install it as your regular user:

```sh
mkdir sudoify-vX.Y.Z
tar -xzf sudoify-vX.Y.Z-linux-ARCH.tar.gz -C sudoify-vX.Y.Z
sh sudoify-vX.Y.Z/install.sh
~/.local/bin/sudoify --version
```

If `~/.local/bin` is not in your `PATH`, `install.sh` says so. It never edits
your shell's startup files, so add this line yourself:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

To update, follow the same steps with the new version. The old version stays
installed, so you can go back to it. The first command below lists what is
installed, and the second switches to the version you name:

```sh
ls ~/.local/lib/sudoify
sh ~/.local/lib/sudoify/current/install.sh --use vX.Y.Z
```

To remove sudoify, with all its versions at once:

```sh
rm -f ~/.local/bin/sudoify
rm -rf ~/.local/lib/sudoify
```

`install.sh` puts each version into `~/.local/lib/sudoify/VERSION/`. The links
`current` and `docs` beside it and `~/.local/bin/sudoify` lead to the version in
use. It refuses to run as root, and to replace a `~/.local/bin/sudoify` or
`~/.local/lib/sudoify/docs` that is not its own link.

## Checking the signature

You can check both the Debian package and the archive this way. You need
`ssh-keygen` from OpenSSH 8.2 or newer and, on Linux, GNU `sha256sum` (on Alpine,
it's in the package `coreutils`). Run the commands in the folder that has your
download.

The first time only, download the file with our public keys, and keep it:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/sudoify-signers
```

When you update later, put the file you kept into the folder with the new
download. Don't fetch a fresh one from the download site, because that would undo
the check.

Every time, download the list of checksums and its signature, and then check them:

```sh
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/SHA256SUMS
curl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/SHA256SUMS.sig
ssh-keygen -Y verify -f sudoify-signers -I sudoify -n sudoify-release -s SHA256SUMS.sig < SHA256SUMS && sha256sum -c --ignore-missing SHA256SUMS
```

The output must say `Good "sudoify-release" signature`, and then the name of your
download with `OK`. If it says anything else, don't install.

On a Mac, use this as the last command instead, with your version in place of
`vX.Y.Z`:

```sh
ssh-keygen -Y verify -f sudoify-signers -I sudoify -n sudoify-release -s SHA256SUMS.sig < SHA256SUMS && grep ' sudoify-vX.Y.Z-darwin-arm64.tar.gz$' SHA256SUMS | shasum -a 256 -c
```

A passing check proves that a release comes from the same people as the first one
you checked. It doesn't prove who those people are.

## Your settings and waiting lists

Updating or removing sudoify leaves your settings and waiting lists alone. If you want to
erase them too:

```sh
rm -rf ~/.config/sudoify ~/.local/state/sudoify
```

The lines about sudoify stay in your AI's instructions file as well. If you remove
sudoify, delete them there, or your AI will keep trying to use it.

## Next

Type `sudoify` in a terminal. It offers to tell your AI about sudoify; press Enter
to say yes. If it doesn't ask, add the [lines for your AI](../README.md#install) to
its instructions file yourself. Then read [the guide](guide.md).
