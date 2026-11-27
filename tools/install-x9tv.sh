#!/bin/sh
# install-x9tv.sh — copy tools/out/x9tv to the projector and (re)start it there.
#
#   tools/build-x9tv.sh && tools/install-x9tv.sh [projector-ip]
#
# Root SSH on :2222 is required (no sftp server on the firmware, hence cat).
# SELinux on the stock firmware forbids writing into a file labelled bin_exec,
# and new files under the payload tree inherit that label, so the binary is
# staged outside the tree, labelled, then renamed in. The running instance is
# stopped by scanning /proc (the firmware has no pkill).
set -e
IP="${1:-${X9_IP:-192.168.0.70}}"
REMOTE=/data/customer/smcast/x9/x9tv
SSH="ssh -p 2222 -o BatchMode=yes -o ConnectTimeout=8 root@$IP"

$SSH "for p in /proc/[0-9]*; do [ \"\$(cat \$p/comm 2>/dev/null)\" = x9tv ] && kill \${p#/proc/} 2>/dev/null; done
      rm -f /data/customer/x9tv.new $REMOTE"
$SSH "cat > /data/customer/x9tv.new" < "$(dirname "$0")/out/x9tv"
$SSH "chmod 755 /data/customer/x9tv.new && chcon user_u:object_r:bin_exec /data/customer/x9tv.new && mv /data/customer/x9tv.new $REMOTE && ls -laZ $REMOTE
      cd /dev/shm && ($REMOTE -addr 0.0.0.0:8090 > /dev/shm/x9tv.log 2>&1 &)
      sleep 1; cat /dev/shm/x9tv.log"
echo "serving: http://$IP:8090/"
