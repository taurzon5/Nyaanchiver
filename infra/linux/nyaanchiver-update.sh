#!/usr/bin/env bash
# The built-in updater's runner, installed as nyaanchiver-update next to the binaries by the zip's
# Makefile (decisions/280). The daemon never replaces its own binary: on "Update now" it writes a
# release tag into <data folder>/update-request, nyaanchiver-update.path sees the file and starts
# nyaanchiver-update.service, which runs this. As root for `make install-system`, as the user for
# `make install-user`. It runs the official install.sh OF THAT TAG, in the same mode, which checks
# the zip's sha256, replaces the binaries, restarts the service and, once they are installed,
# updates the in-app browser's parts too (decisions/283).
#
#   nyaanchiver-update --mode system|user --request FILE --result FILE --daemon BINARY [--service-user NAME]
#
# Root acts on a file the service user wrote, so (decisions/281):
#   - in system mode the request is read and removed AS THE SERVICE USER (runuser), never following
#     a symlink (dd iflag=nofollow), at most 64 bytes; root itself never touches that folder;
#   - the request is removed before anything runs;
#   - the tag must be vX.Y.Z or vX.Y.Z-rc.N and newer than the installed daemon's version
#     (BINARY --version): no downgrades through here;
#   - only this repository's install.sh, over https;
#   - the result goes to FILE, which the unit puts in a folder root owns
#     (/var/lib/nyaanchiver-update/), readable by the service user, written through a temporary file
#     in that same folder.
# The result is a few `key=value` lines (tag, status running|done|failed, started_at, finished_at,
# exit_code, message), a blank line, then the tail of the output. The daemon reads it for
# GET /api/v1/update.
set -euo pipefail

REPO="taurzon5/Nyaanchiver"
TAG_RE='^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$'
OUTPUT_TAIL_LINES=60

main() {
	local mode="" request="" result="" daemon="" service_user=""
	while [ $# -gt 0 ]; do
		case "$1" in
		--mode) mode="${2:-}" && shift ;;
		--request) request="${2:-}" && shift ;;
		--result) result="${2:-}" && shift ;;
		--daemon) daemon="${2:-}" && shift ;;
		--service-user) service_user="${2:-}" && shift ;;
		*) echo "nyaanchiver-update: unknown option $1" >&2 && return 2 ;;
		esac
		shift
	done
	case "$mode" in
	system)
		[ "$(id -u)" = 0 ] || { echo "nyaanchiver-update: --mode system runs as root" >&2 && return 2; }
		[ -n "$service_user" ] || { echo "nyaanchiver-update: --mode system needs --service-user" >&2 && return 2; }
		;;
	user) ;;
	*) echo "nyaanchiver-update: --mode must be system or user" >&2 && return 2 ;;
	esac
	[ -n "$request" ] && [ -n "$result" ] && [ -n "$daemon" ] ||
		{ echo "nyaanchiver-update: --request, --result and --daemon are required" >&2 && return 2; }

	# The path unit may fire for a request already handled (it was removed in the meantime).
	as_owner "$mode" "$service_user" test -e "$request" || as_owner "$mode" "$service_user" test -L "$request" || return 0

	local started content tag="" status=0
	started=$(now)
	# 64 bytes are plenty for a tag; a symlink fails here (ELOOP), a fifo reads empty.
	content=$(as_owner "$mode" "$service_user" dd if="$request" iflag=nofollow,nonblock bs=64 count=1 status=none 2>/dev/null) || content=""
	as_owner "$mode" "$service_user" rm -f -- "$request" || true
	content=$(printf '%s' "$content" | head -n 1 | tr -d '[:space:]')

	if [[ ! $content =~ $TAG_RE ]] || [ "${#content}" -gt 40 ]; then
		# Never the content itself: through a symlink it could be anything the user can read.
		write_result "$result" "" failed "$started" 1 "the request did not hold a release tag (vX.Y.Z or vX.Y.Z-rc.N)" ""
		echo "nyaanchiver-update: the request did not hold a release tag" >&2
		return 1
	fi
	tag=$content

	local installed
	installed=$("$daemon" --version 2>/dev/null | head -n 1 | tr -d '[:space:]') || installed=""
	if ! newer "$tag" "$installed"; then
		write_result "$result" "$tag" failed "$started" 1 "$tag is not newer than the installed version (${installed:-unknown}): no downgrades through the updater" ""
		echo "nyaanchiver-update: $tag is not newer than ${installed:-the installed version}" >&2
		return 1
	fi

	write_result "$result" "$tag" running "$started" "" "installing $tag (installed: $installed)" ""
	local work log
	work=$(mktemp -d)
	log="$work/output.log"
	local install_args=(--version "$tag")
	[ "$mode" = system ] && install_args=(--system --version "$tag")

	echo "Installing $tag over $installed with install.sh of $tag..." | tee "$log"
	if curl --proto '=https' --tlsv1.2 -fsSL -o "$work/install.sh" \
		"https://raw.githubusercontent.com/$REPO/$tag/install.sh" >>"$log" 2>&1; then
		set +e
		if [ "$mode" = system ]; then
			SERVICE_USER="$service_user" bash "$work/install.sh" "${install_args[@]}" </dev/null 2>&1 | tee -a "$log"
			status=${PIPESTATUS[0]}
		else
			bash "$work/install.sh" "${install_args[@]}" </dev/null 2>&1 | tee -a "$log"
			status=${PIPESTATUS[0]}
		fi
		set -e
	else
		echo "failed to download install.sh of $tag from GitHub" | tee -a "$log"
		status=1
	fi

	if [ "$status" = 0 ]; then
		write_result "$result" "$tag" done "$started" 0 "installed $tag" "$log"
	else
		# A failure after `make` stopped the service would leave the app down: start it again. A
		# service that runs is left as it is.
		if [ "$mode" = system ]; then
			systemctl start nyaanchiver.service >>"$log" 2>&1 || true
		else
			systemctl --user start nyaanchiver.service >>"$log" 2>&1 || true
		fi
		write_result "$result" "$tag" failed "$started" "$status" "install.sh of $tag failed (exit $status)" "$log"
	fi
	rm -rf "$work"
	return "$status"
}

# as_owner runs a command as the owner of the request's folder: the service user in system mode,
# so nothing a symlink there points at is opened or removed with root's rights.
as_owner() {
	local mode=$1 user=$2
	shift 2
	if [ "$mode" = system ]; then
		runuser -u "$user" -- "$@"
	else
		"$@"
	fi
}

now() { date -u +%Y-%m-%dT%H:%M:%SZ; }

# newer A B: whether release A is later than B. X.Y.Z numerically, then a release beats its rcs and
# rc.N beats rc.M for N > M, as updates.Newer in the daemon. An unreadable side is never newer.
newer() {
	local re='^v?([0-9]{1,9})\.([0-9]{1,9})\.([0-9]{1,9})(-rc\.([0-9]{1,9}))?$'
	[[ $1 =~ $re ]] || return 1
	local a=("${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" "${BASH_REMATCH[3]}") a_rc="${BASH_REMATCH[5]}"
	[[ $2 =~ $re ]] || return 1
	local b=("${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" "${BASH_REMATCH[3]}") b_rc="${BASH_REMATCH[5]}"
	local i
	for i in 0 1 2; do
		if ((10#${a[i]} != 10#${b[i]})); then
			((10#${a[i]} > 10#${b[i]}))
			return
		fi
	done
	[ -n "$b_rc" ] || return 1
	[ -n "$a_rc" ] || return 0
	((10#$a_rc > 10#$b_rc))
}

# write_result FILE TAG STATUS STARTED EXIT_CODE MESSAGE LOG: the result, through a temporary file in
# the same folder, renamed over the old one, mode 0644 so the service user can read it.
write_result() {
	local file=$1 tag=$2 status=$3 started=$4 code=$5 message=$6 log=$7
	local dir tmp finished=""
	dir=$(dirname "$file")
	[ "$status" = running ] || finished=$(now)
	mkdir -p "$dir"
	tmp=$(mktemp "$dir/.update-result.XXXXXX")
	{
		printf 'tag=%s\nstatus=%s\nstarted_at=%s\nfinished_at=%s\nexit_code=%s\nmessage=%s\n\n' \
			"$tag" "$status" "$started" "$finished" "$code" "$(printf '%s' "$message" | tr -d '\n')"
		if [ -n "$log" ] && [ -f "$log" ]; then
			tail -n "$OUTPUT_TAIL_LINES" "$log" | tail -c 16384
		fi
	} >"$tmp"
	chmod 0644 "$tmp"
	mv -f "$tmp" "$file"
}

# One line: bash reads a script as it runs it, and install.sh replaces this file while main runs.
# `install` writes a new file, but a line read after main returned would come from wherever the old
# one's offset points if it ever overwrote in place.
main "$@"; exit $?
