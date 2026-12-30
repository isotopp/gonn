set -eu
SITE=${GONN_SITE:-'/site'}
GONN=${GONN:-'/usr/local/bin/gonn'}

# gonn checkgroups script: brings the carried groups inside the scope in line
# with the message. Edit the change lines between <<'EOF' and EOF as needed,
# then run it with sh. The last command records the serial as applied
# and dismisses the pending entry.
#
# Scope: !comp.sys comp de
# Serial: 42
# Date: Wed, 19 Feb 2025 21:20:00 +0000
# Sender: Hierarchy Admin <admin@example.net>
# Signature: not checked
# Message-ID: <cg@example.net>
# Skipped lines: 2 (invalid group names, repeats, or groups outside the scope)
# WARNING: this site carries no group in de; applying this script adds the whole hierarchy
# Descriptions left out, not UTF-8, starting with #, or with characters that cannot be seen: comp.hash, comp.latin
# Changes: 4 to add, 2 to remove, 2 to re-moderate, 2 to describe

"$GONN" group apply --site "$SITE" <<'EOF'
add comp.hash moderated
add comp.new unmoderated moderated by nobody, $(touch owned) 'quoted'
add de.leer
add de.neu moderated Straße
remove comp.old
remove comp.older
moderate comp.lang.c false
moderate comp.lang.go true
describe comp.lang.c C, no longer moderated
describe comp.lang.go Go, reviewed
EOF
"$GONN" group control approve --applied --site "$SITE" '<cg@example.net>'
