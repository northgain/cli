#!/bin/bash
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin

# Everything is dropped while the rules are rebuilt, so a failure part way leaves the agent shut off, never open.
iptables -P OUTPUT DROP
ip6tables -P OUTPUT DROP
iptables -F OUTPUT
ip6tables -F OUTPUT

# The hub is the one address on the agents' network the agent may reach, and only at its port. It must be on this container's own network.
if [[ ! ${NG_HUB-} =~ ^([0-9]{1,3}(\.[0-9]{1,3}){3}):([0-9]{1,5})$ ]]; then
	echo "NG_HUB is not the hub's address and port: ${NG_HUB-}" >&2
	exit 1
fi
hub=${BASH_REMATCH[1]} hub_port=${BASH_REMATCH[3]}
if ((hub_port < 1 || hub_port > 65535)); then
	echo "NG_HUB names no port: $NG_HUB" >&2
	exit 1
fi
networks=$(ip -4 -o addr show scope global | awk '{print $4}')
gateways=$(ip -4 route | awk '/^default/ {print $3}')
route=$(ip -4 route get "$hub" 2>&1) || route=""
if [[ -z $route || $route == local* || $route == *" via "* || " $gateways " == *" $hub "* ]]; then
	echo "the hub $hub is not on this container's network" >&2
	exit 1
fi

# A reset fails a connection at once, where TCP would retry for a second after the default refusal.
iptables -N refuse 2>/dev/null || iptables -F refuse
iptables -A refuse -p tcp -j REJECT --reject-with tcp-reset
iptables -A refuse -j REJECT

iptables -A OUTPUT -o lo -j ACCEPT
iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
iptables -A OUTPUT -d "$hub" -p tcp --dport "$hub_port" -j ACCEPT

# A Docker network need not use a private range, so this container's own networks and gateway are refused by address too.
for destination in $networks $gateways \
	0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.0.0.0/24 192.0.2.0/24 \
	192.168.0.0/16 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 224.0.0.0/4 240.0.0.0/4; do
	iptables -A OUTPUT -d "$destination" -j refuse
done
iptables -A OUTPUT -j ACCEPT

ip6tables -A OUTPUT -o lo -j ACCEPT
ip6tables -A OUTPUT -p tcp -j REJECT --reject-with tcp-reset
ip6tables -A OUTPUT -j REJECT
