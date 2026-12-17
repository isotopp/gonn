#!/bin/bash
# Measure revisions of gonn with the load tests, taking turns, and print the
# median and the range of each load.
#
#   tests/load-compare.sh 6f5e521            # one revision: a baseline
#   tests/load-compare.sh 6f5e521 HEAD       # compare two
#
# The load tests and tests/prefill are always those of this working tree, so
# revisions that lack them are measured the same way. Only the gonn binary is
# built from each revision, as a release build is, with disk syncs. A revision
# is a commit: uncommitted changes to gonn are not measured.
#
# The loads, all with random Message-IDs:
#
#   empty    ingest of 2 KB articles, empty history
#   history  ingest of 2 KB articles, ENTRIES entries of history
#   relay    relaying 2 KB articles to a second gonn, empty history
#   large    ingest of 64 KB articles, empty history
#
# The figures are articles accepted per second. relay gives three: relay is
# the rate until the second gonn has every article, relay-in the rate at which
# the first accepts them meanwhile, and relay-cpu the CPU time of the first, in
# seconds.
#
# Settings, from the environment:
#
#   LOADS           loads to run            (empty history relay large)
#   RUNS            runs of each            (3)
#   ARTICLES        articles in a run       (100000)
#   LARGE_ARTICLES  the same for large      (15000, which fit the 1 GiB buffer)
#   CONNS           feeding connections     (4)
#   NEWSGROUPS      groups                  (500)
#   ENTRIES         entries for history     (10000000)
#   DIR             working directory       (~/.cache/gonn-load)
#   FORCE=1         measure on a busy machine, with a warning
#
# The sites are made under DIR, so DIR chooses the disk that is measured. The
# prefilled sites stay there for the next time, one for each revision and
# number of entries; delete them when they are no longer needed. On a
# file system that can clone files (APFS, XFS, Btrfs) a copy costs nothing.
#
# It runs on macOS, whose bash is 3.2, and on Linux.

set -euo pipefail

LOADS=${LOADS:-empty history relay large}
RUNS=${RUNS:-3}
ARTICLES=${ARTICLES:-100000}
LARGE_ARTICLES=${LARGE_ARTICLES:-15000}
CONNS=${CONNS:-4}
NEWSGROUPS=${NEWSGROUPS:-500}
ENTRIES=${ENTRIES:-10000000}
DIR=${DIR:-$HOME/.cache/gonn-load}
FORCE=${FORCE:-0}
MIN_IDLE=90 # percent of CPU time

die() { echo "load-compare: $*" >&2; exit 1; }
warn() { echo "load-compare: warning: $*" >&2; }

# idle prints the percentage of CPU time that was idle over a second or two.
idle() {
	if [ "$(uname)" = Darwin ]; then
		top -l 2 -n 0 -s 2 | awk '/^CPU usage/ {idle = $7} END {print int(idle)}'
	else
		{ head -1 /proc/stat; sleep 2; head -1 /proc/stat; } | awk '
			{total = 0; for (i = 2; i <= 9; i++) total += $i}
			NR == 1 {t = total; id = $5}
			END {print int(100 * ($5 - id) / (total - t))}'
	fi
}

# others lists running load tests, and the gonn processes of any test.
others() { pgrep -fl 'test\.run[= ][^ ]*Test(Transit|Relay)Load|--site [^ ]*gonn-control-' || true; }

# quiet succeeds if nothing else keeps the machine busy. It sets $cpu to the
# idle percentage and says what it found otherwise.
quiet() {
	local running ok=0
	running=$(others)
	if [ -n "$running" ]; then
		warn "another gonn test is running:"
		echo "$running" | head -3 | cut -c 1-160 >&2
		ok=1
	fi
	cpu=$(idle)
	if [ "$cpu" -lt "$MIN_IDLE" ]; then
		warn "the CPUs are only $cpu % idle"
		ok=1
	fi
	return $ok
}

[ $# -gt 0 ] || die "usage: tests/load-compare.sh revision [revision ...]"
root=$(cd "$(dirname "$0")/.." && pwd)
for load in $LOADS; do
	case $load in empty | history | relay | large) ;; *) die "unknown load $load" ;; esac
done

mkdir -p "$DIR/tmp"
DIR=$(cd "$DIR" && pwd)
# The tests put their sites into /tmp instead if the path is longer, because
# of the control socket.
[ ${#DIR} -le 56 ] || die "the path of DIR must have at most 56 characters: $DIR"

revisions=
for revision in "$@"; do
	commit=$(git -C "$root" rev-parse --verify --quiet "$revision^{commit}") || die "no such revision: $revision"
	revisions="$revisions $(echo "$commit" | cut -c 1-12)"
done

if ! quiet; then
	[ "$FORCE" = 1 ] || die "the results would be worthless; wait, or set FORCE=1"
fi

export CGO_ENABLED=0 GOFLAGS=-mod=vendor
export TMPDIR=$DIR/tmp
# The daily expiry must not fall into a run.
GONN_ARTICLES_EXPIRE_AT=$(printf '%02d:00' $(((10#$(date +%H) + 12) % 24)))
export GONN_ARTICLES_EXPIRE_AT

echo "Building the load tests and gonn at$revisions"
(cd "$root" && go test -c -o "$DIR/load.test" ./tests && go build -o "$DIR/prefill" ./tests/prefill)
for rev in $revisions; do
	[ ! -x "$DIR/gonn-$rev" ] || continue
	source=$DIR/tmp/source-$rev
	rm -rf "$source"
	mkdir "$source"
	git -C "$root" archive "$rev" | tar -x -C "$source"
	(cd "$source" && go build -o "$DIR/gonn-$rev" ./cmd/gonn)
	rm -rf "$source"
done

case " $LOADS " in *" history "*)
	for rev in $revisions; do
		[ -d "$DIR/history-$rev-$ENTRIES" ] ||
			"$DIR/prefill" -gonn "$DIR/gonn-$rev" -site "$DIR/history-$rev-$ENTRIES" -entries "$ENTRIES"
	done
	;;
esac

stamp=$(date +%Y%m%d-%H%M%S)
results=$DIR/results-$stamp.txt
logs=$DIR/logs-$stamp
mkdir "$logs"

# measure runs one load on one revision and prints its figures, a line with
# name and value for each.
measure() {
	local load=$1 rev=$2 log=$3
	local test=TestTransitLoad articles=$ARTICLES body=2048 prefill= in=$load
	case $load in
	history) prefill=$DIR/history-$rev-$ENTRIES ;;
	relay) test=TestRelayLoad in=relay-in ;;
	large) articles=$LARGE_ARTICLES body=65536 ;;
	esac
	(cd "$root/tests" && GONN_LOAD_BINARY=$DIR/gonn-$rev GONN_LOAD_ARTICLES=$articles \
		GONN_LOAD_BODY=$body GONN_LOAD_CONNS=$CONNS GONN_LOAD_RANDOM_IDS=1 GONN_LOAD_GROUPS=$NEWSGROUPS \
		GONN_LOAD_PREFILL=$prefill \
		"$DIR/load.test" -test.run "^$test\$" -test.v -test.timeout 15m) >"$log" 2>&1 || return 1
	sed -n -e "s|.*accepted over.*: \([0-9]*\) articles/s.*|$in \1|p" \
		-e "s|.*relayed.*: \([0-9]*\) articles/s.*|relay \1|p" "$log"
	[ "$load" != relay ] ||
		sed -n "s|.*daemon used \([0-9.]*\) s of CPU.*|relay-cpu \1|p" "$log"
}

{
	echo "Machine:    $(uname -srm), $(getconf _NPROCESSORS_ONLN) CPUs, load average$(uptime | sed 's/.*averages*://')"
	echo "Load tests: $(git -C "$root" describe --always --dirty)"
	echo "Directory:  $DIR, $(df -P "$DIR" | awk 'END {print $1}')"
	echo "Settings:   $ARTICLES articles of 2 KB or $LARGE_ARTICLES of 64 KB, $CONNS connections, $NEWSGROUPS groups, $ENTRIES entries"
	echo
	echo "figure run revision value cpu-idle-before"
} | tee "$results"

reversed=
for rev in $revisions; do reversed="$rev $reversed"; done
for load in $LOADS; do
	for run in $(seq "$RUNS"); do
		# Every other round goes backwards, so no revision always comes first.
		order=$revisions
		[ $((run % 2)) -eq 1 ] || order=$reversed
		for rev in $order; do
			sync
			sleep 2
			quiet || true
			log=$logs/$load-$run-$rev.log
			figures=$(measure "$load" "$rev" "$log") && [ -n "$figures" ] || { tail -30 "$log" >&2; die "$load failed on $rev, see $log"; }
			echo "$figures" | while read -r name value; do echo "$name $run $rev $value $cpu"; done | tee -a "$results"
		done
	done
done

# The change is that of the median, against the first revision.
{
	echo
	printf '%-9s  %-12s  %8s  %-15s  %7s  %s\n' figure revision median range change 'least idle'
	for name in ${LOADS/relay/relay relay-in relay-cpu}; do
		first=
		for rev in $revisions; do
			summary=$(awk -v name="$name" -v rev="$rev" '$1 == name && $3 == rev {print $4, $5}' "$results" | sort -n | awk -v name="$name" '
				{rate[NR] = $1; if (NR == 1 || $2 < least) least = $2}
				END {format = name == "relay-cpu" ? "%.1f" : "%.0f"; printf format, (rate[int((NR + 1) / 2)] + rate[int(NR / 2) + 1]) / 2; print "", rate[1] "-" rate[NR], least}')
			set -- $summary
			first=${first:-$1}
			printf '%-9s  %-12s  %8s  %-15s  %7s  %s %%\n' "$name" "$rev" "$1" "$2" \
				"$(awk -v a="$1" -v b="$first" 'BEGIN {printf "%.2fx", a / b}')" "$3"
		done
	done
} | tee -a "$results"
echo
echo "Saved in $results, with the logs in $logs"
