#!/bin/sh
# `make demo-ariza`: one campaign, and the worker that sends it is killed in
# the middle and started again. At the end it prints the numbers of the
# proof card, counted from the provider's own ledger: how many people got no
# message, one, and two or more.
#
#   sh demo-ariza.sh PEOPLE docker compose -p ... -f ...
#
# The stack is already up, with one worker. The program beside this file
# starts the campaign and reads both sides from inside the Compose network.
set -u
people=$1
shift
compose="$*"

# --no-deps: the services are up already.
load() { $compose run --rm --no-deps -T load "$@"; }

worker=""
for one in $($compose ps --quiet worker); do
	worker=$one
done
[ -n "$worker" ] || { echo "demo-ariza: there is no worker"; exit 1; }

echo "== $people kişiye, iki kanaldan bir kampanya başlıyor =="
id=$(load start "$people") || exit 1
load midway "$id" || exit 1

echo "== kampanya $id yarıdayken worker öldürülüyor (SIGKILL) =="
docker kill --signal KILL "$worker" >/dev/null || exit 1
load held "$id" || echo "demo-ariza: the worker held no message when it died; the campaign goes on all the same"

echo "== worker yeniden başlatılıyor: elindeki mesajları, süreleri dolunca, kendisi devralır =="
docker start "$worker" >/dev/null || exit 1

result=0
load check "$id" "$people" || result=1
load proof "$id" || result=1
exit $result
