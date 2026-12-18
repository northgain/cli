#!/bin/bash
# Seals the container as root, checks the seal holds, then becomes the agent with no capabilities. Safe to run again.
set -euo pipefail
# The agent can write to its home, so nothing run as root may be looked up there.
export PATH=/usr/sbin:/usr/bin:/sbin:/bin

refuse() {
	echo "ng-boot: $*, refusing to start." >&2
	exit 1
}

has_capability() {
	local effective
	effective=$(awk '/^CapEff:/ {print $2}' /proc/self/status)
	(((16#$effective >> $1) & 1))
}

rejected() {
	iptables -n -v -x -L refuse | awk '$3 == "REJECT" {sum += $1} END {print sum + 0}'
}

# A refused connection looks the same whether the firewall or the far end refused it, so the firewall's own count decides.
blocked() {
	local before
	before=$(rejected)
	timeout 5 bash -c ': </dev/tcp/"$1"/80' bash "$1" 2>/dev/null || true
	(($(rejected) > before))
}

has_capability 12 || refuse "it needs --cap-add NET_ADMIN to apply the firewall"
has_capability 8 || refuse "it needs --cap-add SETPCAP to drop every capability"
has_capability 7 || refuse "it needs --cap-add SETUID to become the agent"
has_capability 6 || refuse "it needs --cap-add SETGID to become the agent"

# The firewall refuses every private address, so names must be looked up through Docker's resolver on the loopback.
servers=$(awk '$1 == "nameserver" {print $2}' /etc/resolv.conf)
[ -n "$servers" ] || refuse "it has no name server"
for server in $servers; do
	[[ $server == 127.* ]] || refuse "it looks names up at $server, which the firewall blocks; run it on a network ng creates"
done

if ! said=$(/usr/local/lib/ng/firewall 2>&1); then
	refuse "the firewall could not be applied: $said"
fi

mac=$(getent ahostsv4 host.docker.internal | awk 'NR == 1 {print $1}') || true
[ -n "$mac" ] || refuse "host.docker.internal does not resolve, so the firewall cannot be checked"
for address in "$mac" 192.168.0.1 169.254.169.254; do
	blocked "$address" || refuse "the firewall does not block $address"
done

echo "ng-boot: the sandbox is sealed"
export HOME=/home/agent USER=agent PATH=/home/agent/.local/bin:/usr/local/bin:/usr/bin:/bin
cd "$HOME"
exec setpriv --reuid=agent --regid=agent --init-groups --inh-caps=-all --bounding-set=-all --no-new-privs -- /usr/local/lib/ng/session
