#!/bin/sh
set -eu

TMP_STAGE=""
TMP_CURRENT=""
TMP_DOCS=""
TMP_BIN=""
TMP_FILE=""

cleanup() {
	if [ -n "$TMP_STAGE" ] && [ -e "$TMP_STAGE" ]; then
		rm -rf "$TMP_STAGE"
	fi
	if [ -n "$TMP_CURRENT" ] && { [ -e "$TMP_CURRENT" ] || [ -L "$TMP_CURRENT" ]; }; then
		rm -f "$TMP_CURRENT"
	fi
	if [ -n "$TMP_DOCS" ] && { [ -e "$TMP_DOCS" ] || [ -L "$TMP_DOCS" ]; }; then
		rm -f "$TMP_DOCS"
	fi
	if [ -n "$TMP_BIN" ] && { [ -e "$TMP_BIN" ] || [ -L "$TMP_BIN" ]; }; then
		rm -f "$TMP_BIN"
	fi
	if [ -n "$TMP_FILE" ] && { [ -e "$TMP_FILE" ] || [ -L "$TMP_FILE" ]; }; then
		rm -f "$TMP_FILE"
	fi
}
trap cleanup EXIT

usage() {
	cat >&2 <<EOF
Usage: install.sh
       install.sh --use VERSION
EOF
}

if [ "$(id -u)" -eq 0 ]; then
	printf 'install.sh: refusing to run as root; install sudoify as your regular user\n' >&2
	exit 1
fi

if [ -z "${HOME:-}" ]; then
	printf 'install.sh: HOME is not set\n' >&2
	exit 1
fi

HOME_DIR="${HOME%/}"
case "$HOME_DIR" in
	"") HOME_DIR="/" ;;
esac

LIB_DIR="$HOME_DIR/.local/lib/sudoify"
BIN_DIR="$HOME_DIR/.local/bin"
CURRENT_LINK="$LIB_DIR/current"
DOCS_LINK="$LIB_DIR/docs"
BIN_LINK="$BIN_DIR/sudoify"

is_valid_uint() {
	case "$1" in
		0) return 0 ;;
		[1-9]*)
			rest="$1"
			while [ -n "$rest" ]; do
				case "$rest" in
					[0-9]*) rest="${rest#?}" ;;
					*) return 1 ;;
				esac
			done
			return 0
			;;
		*) return 1 ;;
	esac
}

is_valid_version() {
	case "$1" in
		v*.*.*) ;;
		*) return 1 ;;
	esac
	body="${1#v}"
	major="${body%%.*}"
	rem="${body#*.}"
	case "$rem" in
		*.*) ;;
		*) return 1 ;;
	esac
	minor="${rem%%.*}"
	patch="${rem#*.}"
	case "$patch" in
		*.*) return 1 ;;
	esac
	is_valid_uint "$major" && is_valid_uint "$minor" && is_valid_uint "$patch"
}

check_links() {
	if [ -L "$BIN_LINK" ]; then
		target=$(readlink "$BIN_LINK")
		case "$target" in
			"$LIB_DIR/current/sudoify"|"../lib/sudoify/current/sudoify") ;;
			*)
				printf 'install.sh: refusing to replace %s: symlink points to %s, not sudoify\n' "$BIN_LINK" "$target" >&2
				return 1
				;;
		esac
	elif [ -e "$BIN_LINK" ]; then
		printf 'install.sh: refusing to replace %s: not a sudoify-managed link\n' "$BIN_LINK" >&2
		return 1
	fi

	if [ -e "$CURRENT_LINK" ] && [ ! -L "$CURRENT_LINK" ]; then
		printf 'install.sh: refusing to replace %s: not a symlink\n' "$CURRENT_LINK" >&2
		return 1
	fi

	if [ -L "$DOCS_LINK" ]; then
		docs_target=$(readlink "$DOCS_LINK")
		case "$docs_target" in
			"current/docs"|"$LIB_DIR/current/docs") ;;
			*)
				printf 'install.sh: refusing to replace %s: symlink points to %s, not sudoify docs\n' "$DOCS_LINK" "$docs_target" >&2
				return 1
				;;
		esac
	elif [ -e "$DOCS_LINK" ]; then
		printf 'install.sh: refusing to replace %s: not a sudoify-managed link\n' "$DOCS_LINK" >&2
		return 1
	fi
	return 0
}

# move_over puts $1 in the place of $2, never into the folder that $2 links to.
move_over() {
	if [ "$(uname -s)" = "Darwin" ]; then
		mv -h "$1" "$2"
	else
		mv -T "$1" "$2"
	fi
}

switch_links() {
	ver="$1"

	TMP_CURRENT="$LIB_DIR/.current-tmp-$$"
	rm -f "$TMP_CURRENT"
	ln -s "$ver" "$TMP_CURRENT"
	move_over "$TMP_CURRENT" "$CURRENT_LINK"
	TMP_CURRENT=""

	if [ -d "$LIB_DIR/$ver/docs" ] && [ ! -L "$LIB_DIR/$ver/docs" ]; then
		TMP_DOCS="$LIB_DIR/.docs-tmp-$$"
		rm -f "$TMP_DOCS"
		ln -s "current/docs" "$TMP_DOCS"
		move_over "$TMP_DOCS" "$DOCS_LINK"
		TMP_DOCS=""
	elif [ -L "$DOCS_LINK" ]; then
		rm -f "$DOCS_LINK"
	fi

	TMP_BIN="$BIN_DIR/.sudoify-tmp-$$"
	rm -f "$TMP_BIN"
	ln -s "../lib/sudoify/current/sudoify" "$TMP_BIN"
	move_over "$TMP_BIN" "$BIN_LINK"
	TMP_BIN=""
}

print_path_notice() {
	case ":${PATH:-}:" in
		*":$BIN_DIR:"*|*":$BIN_DIR/:"*) ;;
		*)
			printf '%s is not in PATH; shell startup files were not changed.\n' "$BIN_DIR"
			printf 'To run sudoify by name, add it yourself: export PATH="$HOME/.local/bin:$PATH"\n'
			;;
	esac
}

copy_file_atomic() {
	src="$1"
	dst="$2"
	mode="$3"
	TMP_FILE="${dst}.tmp-$$"
	rm -f "$TMP_FILE"
	cp "$src" "$TMP_FILE"
	chmod "$mode" "$TMP_FILE"
	mv -f "$TMP_FILE" "$dst"
	TMP_FILE=""
}

copy_docs_dir() {
	src_docs="$1"
	dst_docs="$2"
	use_atomic="$3"
	if [ ! -d "$src_docs" ] || [ -L "$src_docs" ]; then
		return 0
	fi
	made_dir=0
	for doc_file in "$src_docs"/*; do
		if [ ! -f "$doc_file" ] || [ -L "$doc_file" ]; then
			continue
		fi
		if [ "$made_dir" -eq 0 ]; then
			if [ ! -d "$dst_docs" ]; then
				mkdir "$dst_docs"
				chmod 0755 "$dst_docs"
			fi
			made_dir=1
		fi
		base=$(basename -- "$doc_file")
		if [ "$use_atomic" -eq 1 ]; then
			copy_file_atomic "$doc_file" "$dst_docs/$base" 0644
		else
			cp "$doc_file" "$dst_docs/$base"
			chmod 0644 "$dst_docs/$base"
		fi
	done
}

MODE="install"
TARGET_VERSION=""

if [ "$#" -eq 0 ]; then
	MODE="install"
elif [ "$#" -eq 1 ] && { [ "$1" = "-h" ] || [ "$1" = "--help" ]; }; then
	usage
	exit 0
elif [ "$#" -eq 2 ] && [ "$1" = "--use" ]; then
	MODE="use"
	TARGET_VERSION="$2"
else
	usage
	exit 2
fi

if [ "$MODE" = "use" ]; then
	if ! is_valid_version "$TARGET_VERSION"; then
		printf 'install.sh: invalid version %s (expected vX.Y.Z)\n' "$TARGET_VERSION" >&2
		exit 1
	fi
	if [ ! -f "$LIB_DIR/$TARGET_VERSION/sudoify" ] || [ -L "$LIB_DIR/$TARGET_VERSION/sudoify" ] || [ ! -x "$LIB_DIR/$TARGET_VERSION/sudoify" ]; then
		printf 'install.sh: version %s is not installed\n' "$TARGET_VERSION" >&2
		exit 1
	fi
	check_links || exit 1
	mkdir -p "$BIN_DIR"
	switch_links "$TARGET_VERSION"
	printf 'sudoify is now using %s\n' "$TARGET_VERSION"
	print_path_notice
	exit 0
fi

SRC_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if [ ! -f "$SRC_DIR/sudoify" ] || [ -L "$SRC_DIR/sudoify" ]; then
	printf 'install.sh: missing sudoify binary in %s\n' "$SRC_DIR" >&2
	exit 1
fi
if [ ! -x "$SRC_DIR/sudoify" ]; then
	printf 'install.sh: %s/sudoify is not executable\n' "$SRC_DIR" >&2
	exit 1
fi
if [ ! -f "$SRC_DIR/install.sh" ] || [ -L "$SRC_DIR/install.sh" ]; then
	printf 'install.sh: missing install.sh in %s\n' "$SRC_DIR" >&2
	exit 1
fi

VERSION=""
VERSION_OUT=$("$SRC_DIR/sudoify" --version)
OLD_IFS="$IFS"
IFS='
'
for line in $VERSION_OUT; do
	case "$line" in
		"sudoify "*) VERSION="${line#sudoify }" ;;
	esac
done
IFS="$OLD_IFS"

if ! is_valid_version "$VERSION"; then
	printf 'install.sh: could not determine a valid vX.Y.Z version from %s/sudoify (got %s)\n' "$SRC_DIR" "$VERSION" >&2
	exit 1
fi

check_links || exit 1

VERSION_DIR="$LIB_DIR/$VERSION"
if [ -e "$VERSION_DIR" ] || [ -L "$VERSION_DIR" ]; then
	if [ ! -d "$VERSION_DIR" ] || [ -L "$VERSION_DIR" ]; then
		printf 'install.sh: refusing to install into %s: not a regular directory\n' "$VERSION_DIR" >&2
		exit 1
	fi
	if { [ -e "$VERSION_DIR/docs" ] || [ -L "$VERSION_DIR/docs" ]; } && { [ ! -d "$VERSION_DIR/docs" ] || [ -L "$VERSION_DIR/docs" ]; }; then
		printf 'install.sh: refusing to install into %s/docs: not a regular directory\n' "$VERSION_DIR" >&2
		exit 1
	fi
fi

mkdir -p "$LIB_DIR" "$BIN_DIR"

if [ -e "$VERSION_DIR" ] || [ -L "$VERSION_DIR" ]; then
	copy_file_atomic "$SRC_DIR/sudoify" "$VERSION_DIR/sudoify" 0755
	copy_file_atomic "$SRC_DIR/install.sh" "$VERSION_DIR/install.sh" 0755
	if [ -f "$SRC_DIR/README.md" ] && [ ! -L "$SRC_DIR/README.md" ]; then
		copy_file_atomic "$SRC_DIR/README.md" "$VERSION_DIR/README.md" 0644
	fi
	if [ -f "$SRC_DIR/LICENSE" ] && [ ! -L "$SRC_DIR/LICENSE" ]; then
		copy_file_atomic "$SRC_DIR/LICENSE" "$VERSION_DIR/LICENSE" 0644
	fi
	if [ -f "$SRC_DIR/NOTICE" ] && [ ! -L "$SRC_DIR/NOTICE" ]; then
		copy_file_atomic "$SRC_DIR/NOTICE" "$VERSION_DIR/NOTICE" 0644
	fi
	if [ -f "$SRC_DIR/THIRD_PARTY_LICENSES" ] && [ ! -L "$SRC_DIR/THIRD_PARTY_LICENSES" ]; then
		copy_file_atomic "$SRC_DIR/THIRD_PARTY_LICENSES" "$VERSION_DIR/THIRD_PARTY_LICENSES" 0644
	fi
	copy_docs_dir "$SRC_DIR/docs" "$VERSION_DIR/docs" 1
else
	TMP_STAGE="$LIB_DIR/.stage-$VERSION-$$"
	rm -rf "$TMP_STAGE"
	mkdir "$TMP_STAGE"
	cp "$SRC_DIR/sudoify" "$TMP_STAGE/sudoify"
	chmod 0755 "$TMP_STAGE/sudoify"
	cp "$SRC_DIR/install.sh" "$TMP_STAGE/install.sh"
	chmod 0755 "$TMP_STAGE/install.sh"
	if [ -f "$SRC_DIR/README.md" ] && [ ! -L "$SRC_DIR/README.md" ]; then
		cp "$SRC_DIR/README.md" "$TMP_STAGE/README.md"
		chmod 0644 "$TMP_STAGE/README.md"
	fi
	if [ -f "$SRC_DIR/LICENSE" ] && [ ! -L "$SRC_DIR/LICENSE" ]; then
		cp "$SRC_DIR/LICENSE" "$TMP_STAGE/LICENSE"
		chmod 0644 "$TMP_STAGE/LICENSE"
	fi
	if [ -f "$SRC_DIR/NOTICE" ] && [ ! -L "$SRC_DIR/NOTICE" ]; then
		cp "$SRC_DIR/NOTICE" "$TMP_STAGE/NOTICE"
		chmod 0644 "$TMP_STAGE/NOTICE"
	fi
	if [ -f "$SRC_DIR/THIRD_PARTY_LICENSES" ] && [ ! -L "$SRC_DIR/THIRD_PARTY_LICENSES" ]; then
		cp "$SRC_DIR/THIRD_PARTY_LICENSES" "$TMP_STAGE/THIRD_PARTY_LICENSES"
		chmod 0644 "$TMP_STAGE/THIRD_PARTY_LICENSES"
	fi
	copy_docs_dir "$SRC_DIR/docs" "$TMP_STAGE/docs" 0
	chmod 0755 "$TMP_STAGE"
	move_over "$TMP_STAGE" "$VERSION_DIR"
	TMP_STAGE=""
fi

switch_links "$VERSION"
printf 'Installed sudoify %s to %s\n' "$VERSION" "$VERSION_DIR"
print_path_notice
