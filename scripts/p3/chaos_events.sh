# Process-level fault schedule for P3-05, sourced by run_scenario.sh when
# P3_CHAOS=scripts/p3/chaos_events.sh. It runs in a subshell alongside the
# simulator and uses run_scenario.sh's `compose` function, so it only touches
# THIS scenario's isolated compose project. Offsets are seconds from simulator
# start; every action is logged with a UTC timestamp so its effect can be
# matched against queue-depth.csv, pg-activity.csv and the simulator output.
ts() { date -u +%T; }
at() { local target=$1; while [ "$(( $(date +%s) - chaos_t0 ))" -lt "$target" ]; do sleep 1; done; }
# Offsets count from the first created order, not from script start: the
# containerised simulator compiles before it sends traffic.
until [ "$(compose exec -T postgres psql -U tomato -d tomato -Atc 'SELECT count(*) FROM orders' 2>/dev/null | tr -d '\r')" -gt 0 ] 2>/dev/null; do sleep 1; done
echo "$(ts) first order observed; schedule starts"
chaos_t0=$(date +%s)

at 30;  echo "$(ts) worker graceful restart";        compose restart worker
at 50;  echo "$(ts) redis FLUSHALL (presence, sessions cache, GEO lost)"; compose exec -T redis redis-cli FLUSHALL
at 70;  echo "$(ts) redis stop (outage begins)";     compose stop redis
at 85;  echo "$(ts) redis start (outage ends)";      compose start redis
at 100; echo "$(ts) worker SIGKILL (crash mid-lease)"; compose kill -s KILL worker
at 104; echo "$(ts) worker start after crash";       compose start worker
at 120; echo "$(ts) api restart (streams/connections dropped)"; compose restart api
at 140; echo "$(ts) worker SIGKILL again";           compose kill -s KILL worker
at 141; echo "$(ts) worker start";                   compose start worker
echo "$(ts) chaos schedule complete"
