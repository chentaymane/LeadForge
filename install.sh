#!/usr/bin/env sh
set -eu

APP="leadforge"
MODULE="github.com/chentaymane/LeadForge"
INSTALL_DIR="${LEADFORGE_INSTALL_DIR:-}"
MODIFY_PATH=1
TMP_DIR=""

cleanup() {
	if [ -n "$TMP_DIR" ]; then rm -rf "$TMP_DIR"; fi
}
trap cleanup EXIT INT TERM

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
	CYAN=$(printf '\033[36m')
	GREEN=$(printf '\033[32m')
	RED=$(printf '\033[31m')
	DIM=$(printf '\033[2m')
	RESET=$(printf '\033[0m')
else
	CYAN=""; GREEN=""; RED=""; DIM=""; RESET=""
fi

info() { printf '%s›%s %s\n' "$CYAN" "$RESET" "$*"; }
ok()   { printf '%s✓%s %s\n' "$GREEN" "$RESET" "$*"; }
fail() { printf '%s✗%s %s\n' "$RED" "$RESET" "$*" >&2; exit 1; }

usage() {
	cat <<EOF
LeadForge installer

USAGE
  ./install.sh [--dir <folder>] [--no-modify-path]

OPTIONS
  --dir <folder>      Install into this folder (default: /usr/local/bin if writable, else ~/.local/bin)
  --no-modify-path    Don't add the install folder to your shell PATH
  -h, --help          Show this help

ENVIRONMENT
  LEADFORGE_INSTALL_DIR   Same as --dir
  LEADFORGE_VERSION       Version for remote "go install" (default: master)
EOF
}

while [ $# -gt 0 ]; do
	case "$1" in
		--dir)
			[ $# -ge 2 ] || fail "--dir requires a folder"
			INSTALL_DIR="$2"
			shift 2
			;;
		--dir=*)
			INSTALL_DIR="${1#--dir=}"
			shift
			;;
		--no-modify-path)
			MODIFY_PATH=0
			shift
			;;
		-h|--help)
			usage
			exit 0
			;;
		*)
			fail "unknown option: $1 (try --help)"
			;;
	esac
done

command -v go >/dev/null 2>&1 || fail "Go 1.26.10+ is required to build LeadForge. Install it from https://go.dev/dl/ and re-run."

SCRIPT_DIR=$(cd "$(dirname "$0")" 2>/dev/null && pwd || pwd)
TMP_DIR=$(mktemp -d 2>/dev/null || mktemp -d -t leadforge)
BIN_NAME="$APP$(go env GOEXE)"
BIN="$TMP_DIR/$BIN_NAME"

if [ -f "$SCRIPT_DIR/go.mod" ] && [ -f "$SCRIPT_DIR/main.go" ] && grep -Eq '^module (leadforge|github.com/chentaymane/LeadForge)$' "$SCRIPT_DIR/go.mod" 2>/dev/null; then
	info "Building LeadForge from source…"
	(cd "$SCRIPT_DIR" && go build -trimpath -ldflags "-s -w" -o "$BIN" .)
	cp "$BIN" "$SCRIPT_DIR/$BIN_NAME.tmp"
	chmod 755 "$SCRIPT_DIR/$BIN_NAME.tmp"
	mv -f "$SCRIPT_DIR/$BIN_NAME.tmp" "$SCRIPT_DIR/$BIN_NAME"
	ok "Updated project binary: $SCRIPT_DIR/$BIN_NAME"
else
	info "Installing LeadForge via go install…"
	GOBIN="$TMP_DIR" go install "$MODULE@${LEADFORGE_VERSION:-master}"
fi

[ -x "$BIN" ] || fail "Build failed: no binary was produced."

if [ -z "$INSTALL_DIR" ]; then
	if [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
		INSTALL_DIR=/usr/local/bin
	elif [ -n "${HOME:-}" ]; then
		INSTALL_DIR="$HOME/.local/bin"
	else
		fail "cannot determine an install folder; pass --dir <folder>"
	fi
fi

mkdir -p "$INSTALL_DIR" || fail "cannot create install folder: $INSTALL_DIR"
INSTALL_DIR=$(cd "$INSTALL_DIR" && pwd)
TARGET="$INSTALL_DIR/$BIN_NAME"
cp "$BIN" "$TARGET.tmp"
chmod 755 "$TARGET.tmp"
mv -f "$TARGET.tmp" "$TARGET"
ok "Installed $APP to $TARGET"

add_path_line() {
	rc="$1"
	line="$2"
	if [ -f "$rc" ] && grep -Fq "$line" "$rc" 2>/dev/null; then
		return 1
	fi
	if [ -f "$rc" ] && [ -s "$rc" ] && [ -n "$(tail -c 1 "$rc" 2>/dev/null)" ]; then
		printf '\n' >> "$rc"
	fi
	printf '\n# Added by LeadForge installer\n%s\n' "$line" >> "$rc"
	return 0
}

case ":$PATH:" in
	*":$INSTALL_DIR:"*)
		ok "Run from any folder: leadforge --version"
		;;
	*)
		UPDATED=0
		if [ "$MODIFY_PATH" -eq 1 ] && [ -n "${HOME:-}" ]; then
			FOUND=0
			EXPORT_LINE="export PATH=\"\$PATH:$INSTALL_DIR\""
			for rc in "$HOME/.profile" "$HOME/.bashrc" "$HOME/.zshrc"; do
				[ -f "$rc" ] || continue
				FOUND=1
				if add_path_line "$rc" "$EXPORT_LINE"; then UPDATED=1; fi
			done
			FISH_RC="$HOME/.config/fish/config.fish"
			if [ -f "$FISH_RC" ]; then
				FOUND=1
				if add_path_line "$FISH_RC" "fish_add_path \"$INSTALL_DIR\""; then UPDATED=1; fi
			fi
			if [ "$FOUND" -eq 0 ]; then
				if add_path_line "$HOME/.profile" "$EXPORT_LINE"; then UPDATED=1; fi
			fi
		fi
		if [ "$UPDATED" -eq 1 ]; then
			ok "Added $INSTALL_DIR to PATH in your shell profile"
			printf '%sRestart your terminal or run: exec $SHELL -l%s\n' "$DIM" "$RESET"
			printf 'Then run from any folder: %s\n' "$APP --version"
		else
			printf '%sNote:%s %s is not on PATH. Add it to PATH or re-run with a folder that is.\n' "$DIM" "$RESET" "$INSTALL_DIR"
		fi
		;;
esac
