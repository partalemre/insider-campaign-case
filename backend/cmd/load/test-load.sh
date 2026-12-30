#!/bin/sh
# The scenarios of `make test-load`, against a stack that is already up. The
# program beside this file starts campaigns and judges them from inside the
# Compose network; what is done to the containers is done here.
#
#   sh test-load.sh PEOPLE CHAOS_PEOPLE docker compose -p ... -f ...
#
# Every scenario runs, also after one that failed. Exits 1 with the names of
# those that failed.
set -u
people=$1 chaos=$2
shift 2
compose="$*"
failed=""

# --no-deps: without it Compose would start the provider that a scenario stopped.
load() { $compose run --rm --no-deps -T load "$@"; }

workers() { $compose up --detach --wait --no-deps --scale "worker=$1" worker; }

# The container of one worker; any of them will do.
a_worker() {
	for one in $($compose ps --quiet worker); do
		echo "$one"
		return
	done
	return 1
}

scenario() {
	name=$1
	shift
	echo "== $name =="
	began=$(date +%s)
	"$@" || failed="$failed $name"
	echo "== $name took $(($(date +%s) - began)) seconds =="
}

# Thousands of messages through this many workers.
crowd() {
	workers "$1" && id=$(load start "$people") && load check "$id" "$people"
}

# Stops one worker while it holds messages. $1 stops it, $2 lets it go on.
# The provider answers late meanwhile, so a worker is nearly always waiting
# for an answer; if it held nothing all the same, this is tried again.
stop_a_holder() {
	for try in 1 2 3; do
		load midway "$id" && docker $1 "$victim" || return 1
		load held "$id" && return
		docker $2 "$victim"
	done
	return 1
}

# A worker dies and does not come back until the campaign is over: the
# others must take over what it held.
kill_a_worker() {
	victim=$(a_worker) && id=$(load start "$chaos") || return 1
	result=0
	stop_a_holder "kill --signal KILL" start || result=1
	load check "$id" "$chaos" || result=1
	docker start "$victim" || result=1
	return $result
}

# A worker is frozen until the campaign is over, which is longer than its
# hold on its messages lasts. When it goes on it must send none of them.
freeze_a_worker() {
	victim=$(a_worker) && id=$(load start "$chaos") || return 1
	result=0
	stop_a_holder pause unpause || result=1
	load check "$id" "$chaos" || result=1
	before=$(load requests "$id") || result=1
	docker unpause "$victim" || result=1
	load quiet "$id" "$before" || result=1
	load check "$id" "$chaos" || result=1
	return $result
}

# A service is restarted in the middle of a campaign, which must still have
# messages to send when the service is back.
restart() {
	id=$(load start "$chaos") || return 1
	result=0
	load midway "$id" || result=1
	$compose restart "$1" || return 1
	load open "$id" || result=1
	load check "$id" "$chaos" || result=1
	return $result
}

# Three people, and no provider from before the approval until 30 seconds
# after it. Nobody may end as "failed" for that.
outage() {
	$compose stop provider || return 1
	result=0
	id=$(load start 3) && load outage "$id" 30 || result=1
	$compose start provider || return 1
	load check "$id" 3 || result=1
	return $result
}

scenario one-worker crowd 1
scenario three-workers crowd 3
scenario worker-killed kill_a_worker
scenario worker-frozen freeze_a_worker
scenario database-restarted restart db
scenario provider-restarted restart provider
scenario server-restarted restart server
scenario provider-away-30-seconds outage

if [ -n "$failed" ]; then
	echo "== these scenarios failed:$failed =="
	exit 1
fi
