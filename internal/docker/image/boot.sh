#!/bin/bash
set -euo pipefail
# The agent can write to its home, so nothing run as root may be looked up there.
export PATH=/usr/sbin:/usr/bin:/sbin:/bin

refuse() {
	echo "ng-boot: $*, refusing to start." >&2
	exit 1
}

require_capability() {
	local effective
	effective=$(awk '/^CapEff:/ {print $2}' /proc/self/status)
	(((16#$effective >> $1) & 1)) || refuse "it needs --cap-add $2 $3"
}

rejected() {
	iptables -n -v -x -L refuse | awk '$3 == "REJECT" {sum += $1} END {print sum + 0}'
}

# A refused connection looks the same whether the firewall or the far end refused it, so the firewall's own count decides.
blocked() {
	local before
	before=$(rejected)
	timeout 5 bash -c ': </dev/tcp/"$1"/"$2"' bash "$1" "$2" 2>/dev/null || true
	(($(rejected) > before))
}

require_capability 12 NET_ADMIN "to apply the firewall"
require_capability 8 SETPCAP "to drop every capability"
require_capability 7 SETUID "to become the agent"
require_capability 6 SETGID "to become the agent"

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
	blocked "$address" 80 || refuse "the firewall does not block $address"
done

# The firewall checked NG_HUB as it applied it. Only the hub's port is open: the gateway, its other ports and another agent are refused.
# The rule is checked, not tried, as a hub that is down leaves a try waiting on an address no one answers.
hub=${NG_HUB%:*} hub_port=${NG_HUB##*:}
iptables -C OUTPUT -d "$hub" -p tcp --dport "$hub_port" -j ACCEPT 2>/dev/null || refuse "the firewall does not let it reach the hub at $NG_HUB"
other_port=80
((hub_port != other_port)) || other_port=81
blocked "$hub" "$other_port" || refuse "the firewall does not block the hub's port $other_port"
# Agents are given addresses from the upper half of the network, as this one was, so the one beside it is where another agent would be.
own=$(ip -4 -o addr show scope global | awk 'NR == 1 {sub("/.*", "", $4); print $4}')
last=${own##*.}
neighbour=${own%.*}.$((last < 254 ? last + 1 : last - 1))
for address in $(ip -4 route | awk '/^default/ {print $3}') "$neighbour"; do
	blocked "$address" "$hub_port" || refuse "the firewall does not block $address on the agents' network"
done

export HOME=/home/agent USER=agent PATH=/home/agent/.local/bin:/usr/local/bin:/usr/bin:/bin
cd "$HOME"
# Named in full: the PATH is now the agent's, and this still runs as root with the boot's capabilities.
exec /usr/bin/setpriv --reuid=agent --regid=agent --init-groups --inh-caps=-all --bounding-set=-all --no-new-privs -- /usr/local/lib/ng/session
