#!/bin/sh
# Firewall container tenant mini-SumoPod (idempoten, aman dijalankan
# berkala via cron tiap menit untuk network tenant baru).
# Blokir container (jaringan bridge Docker) mengakses:
#  - metadata cloud 169.254.169.254
#  - jaringan privat RFC1918 (10/8, 172.16/12, 192.168/16)
#    -> termasuk host, stack mini-SumoPod, fallback TopupSini,
#       dan jaringan internal provider.
# Internet publik tetap boleh (template butuh update/plugin).
# Pengecualian yang wajib:
#  - koneksi balasan (ESTABLISHED,RELATED) untuk port terpublish
#  - trafik intra-subnet satu network Docker yang sama
#    (frontend->backend, wordpress->mariadb pendamping).
#    Isolasi antar-deployment tetap dijaga ICC mati per network
#    + DROP lintas subnet privat di bawah.
set -eu

add_rule() {
  if ! iptables -C DOCKER-USER "$@" 2>/dev/null; then
    iptables -I DOCKER-USER "$@"
  fi
}

# DROP dulu (di bawah), ACCEPT disisipkan di atasnya sesudah ini.
add_rule -s 172.16.0.0/12 -d 169.254.0.0/16 -j DROP
add_rule -s 172.16.0.0/12 -d 10.0.0.0/8 -j DROP
add_rule -s 172.16.0.0/12 -d 192.168.0.0/16 -j DROP
add_rule -s 172.16.0.0/12 -d 172.16.0.0/12 -j DROP

# Intra-subnet tiap network Docker (stack + tenant).
for net in $(docker network ls -q); do
  subnet=$(docker network inspect "$net" \
    --format '{{range .IPAM.Config}}{{.Subnet}}{{end}}' 2>/dev/null || true)
  case "$subnet" in
    172.*) add_rule -s "$subnet" -d "$subnet" -j ACCEPT ;;
  esac
done

# Koneksi balasan paling atas.
add_rule -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT

echo "DOCKER-USER tenant firewall aktif:"
iptables -L DOCKER-USER -n --line-numbers

# Jalur INPUT: container -> IP host sendiri (gateway/private/public)
# tidak melewati FORWARD/DOCKER-USER. Blokir semua port host dari
# bridge Docker kecuali koneksi balasan. Port terpublish container
# adalah DNAT/FORWARD, tidak terpengaruh aturan INPUT ini.
add_input() {
  if ! iptables -C INPUT "$@" 2>/dev/null; then
    iptables -I INPUT "$@"
  fi
}
add_input -s 172.16.0.0/12 -j DROP
add_input -s 172.16.0.0/12 -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
