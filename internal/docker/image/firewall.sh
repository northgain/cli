#!/bin/bash
# Public internet only. The Mac, private and link-local ranges, cloud metadata, Docker's networks and IPv6 are refused.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin

# Everything is dropped while the rules are rebuilt, so a failure part way leaves the agent shut off, never open.
iptables -P OUTPUT DROP
ip6tables -P OUTPUT DROP
iptables -F OUTPUT
ip6tables -F OUTPUT

# A reset fails a connection at once, where TCP would retry for a second after the default refusal.
iptables -N refuse 2>/dev/null || iptables -F refuse
iptables -A refuse -p tcp -j REJECT --reject-with tcp-reset
iptables -A refuse -j REJECT

iptables -A OUTPUT -o lo -j ACCEPT
iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT

# A Docker network need not use a private range, so this container's own networks and gateway are refused by address too.
networks=$(ip -4 -o addr show scope global | awk '{print $4}')
gateways=$(ip -4 route | awk '/^default/ {print $3}')
for destination in $networks $gateways \
	0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.0.0.0/24 192.0.2.0/24 \
	192.168.0.0/16 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 224.0.0.0/4 240.0.0.0/4; do
	iptables -A OUTPUT -d "$destination" -j refuse
done
iptables -A OUTPUT -j ACCEPT

ip6tables -A OUTPUT -o lo -j ACCEPT
ip6tables -A OUTPUT -p tcp -j REJECT --reject-with tcp-reset
ip6tables -A OUTPUT -j REJECT
