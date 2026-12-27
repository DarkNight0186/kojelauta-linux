#!/bin/bash
# Plays both games with a stand-in and the real mod in a throwaway home. e2e.sh [seconds for each step]
# Needs mono-mcs, mono-runtime, curl and python3. Close Kojelauta first: it uses the same ports.
cd "$(dirname "$0")"; HERE=$PWD; B=$HERE/../dist/kojelauta; T=$(mktemp -d); export HOME=$T; unset XDG_DATA_HOME XDG_CONFIG_HOME
STEP=${1:-4}; U=http://127.0.0.1:8808; bad=0
ok() { if eval "$2"; then echo "ok    $1"; else echo "FAIL  $1"; bad=1; fi; }
get() { curl -s --noproxy '*' -m 3 "$@"; }
code() { get -o /dev/null -w '%{http_code}' "$@"; }
post() { get -X POST -H 'X-Kojelauta: 1' -d "$2" "$U/api/$1"; }
# is checks the first message of the live stream, or the status, with a Python expression.
is() { get -N $U/live | head -n 1 | sed 's/^data: //' | python3 -c "import json,sys; d=json.load(sys.stdin); sys.exit(0 if ($1) else 1)" 2>/dev/null; }
# soon waits until the same is true, for up to twenty seconds.
soon() { for i in $(seq 100); do is "$1" && return 0; sleep .1; done; get -N $U/live | head -n 1; return 1; }
status() { get $U/api/status | python3 -c "import json,sys; d=json.load(sys.stdin); sys.exit(0 if ($1) else 1)" 2>/dev/null; }

S=$T/standin; mkdir $S; O="mcs -target:library -out:$S"
$O/UnityEngine.dll standin/UnityEngine.cs && $O/PlayMaker.dll -r:$S/UnityEngine.dll standin/PlayMaker.cs && $O/MSCLoader.dll standin/MSCLoader.cs &&
  mcs -out:$S/Game.exe -r:$S/UnityEngine.dll -r:$S/PlayMaker.dll -r:$S/MSCLoader.dll standin/Game.cs || exit 1

$B run --headless > $T/log 2>&1 & P=$!; sleep 1.5
ok "starts without a game" "status 'd[\"title\"]==\"No game is set up yet\" and not d[\"live\"] and len(d[\"games\"])==2'"
(cd $S; exec mono Game.exe $HERE/../app/mod/Kojelauta.dll $STEP > $T/game.log 2>&1) & G=$!
ok "on foot" "soon 'd[\"live\"] and d[\"car\"] is None and d[\"game\"]==\"msc\" and d[\"driver\"][\"clock\"]==\"13:07\"'"
ok "in the Satsuma" "soon 'd[\"car\"]=={\"name\":\"Satsuma\",\"speed\":72,\"rpm\":3210,\"max\":8000,\"gear\":\"2\",\"fuel\":.5,\"temp\":83}'"
ok "the headline names the car" "status 'd[\"on\"] and d[\"detail\"]==\"In the Satsuma\"'"
ok "wear, needs and clock" "soon 'd[\"parts\"][\"wear\"]==[[\"Piston 1\",12],[\"Alternator\",77]] and d[\"driver\"][\"needs\"]==[[\"Thirst\",41]] and d[\"driver\"][\"belt\"] is False'"
ok "on foot again" "soon 'd[\"live\"] and d[\"car\"] is None'"
ok "in the taxi" "soon 'd[\"game\"]==\"mwc\" and d[\"car\"] and d[\"car\"][\"name\"]==\"Machtwagen\" and d[\"car\"][\"gear\"]==\"R\" and d[\"car\"][\"speed\"]==7.25 and d[\"car\"][\"fuel\"]==.5'"
post report '{}' > $T/report
ok "car report" "grep -q 'JOBS/TAXIJOB/MACHTWAGEN/VINP_Alternator/Alternator(VINXX);Data;Wear;55' $T/report && grep -q 'GLOBAL;;PlayerMoney;3000' $T/report"
wait $G
ok "the game is gone" "soon 'not d[\"live\"] and d[\"car\"] is None'"
ok "no errors in the mod" "! grep ERROR $T/game.log"

KEY=$(cat $T/.config/kojelauta/key); LAN=$(status 'True' && get $U/api/status | python3 -c "import json,sys; print(json.load(sys.stdin)['url'].split('/?')[0])")
ok "the key is private" "[ \"\$(stat -c %a $T/.config/kojelauta/key)\" = 600 ]"
if [ -n "$LAN" ]; then
  ok "the network needs the key" "[ $(code $LAN/) = 403 ] && [ $(code $LAN/live) = 403 ] && [ $(code "$LAN/?k=wrong") = 403 ]"
  ok "the key opens the dashboard" "[ $(code "$LAN/?k=$KEY") = 200 ] && [ $(code -H "Cookie: kojelauta=$KEY" $LAN/) = 200 ]"
  ok "the setup stays on this PC" "[ $(code "$LAN/setup?k=$KEY") = 403 ] && [ $(code "$LAN/api/status?k=$KEY") = 403 ] && [ $(code -X POST -H 'X-Kojelauta: 1' "$LAN/api/quit?k=$KEY") = 403 ]"
fi
ok "another host name is refused" "[ $(code -H 'Host: evil.example' $U/api/status) = 403 ] && [ $(code -H 'Host: evil.example' $U/) = 403 ]"
ok "another website cannot press buttons" "[ $(code -X POST $U/api/quit) = 403 ]"
ok "unknown pages" "[ $(code $U/nothing) = 404 ] && [ $(code $U/../key) = 404 ] && [ $(code -X DELETE $U/) = 405 ]"
ok "a second copy without a window ends" "$B run --headless | grep -q 'already running'"
post demo '{"game":"mwc"}' > /dev/null; sleep .5
ok "demo" "is 'd[\"demo\"] and d[\"car\"][\"name\"]==\"Corris Rivett\"'"
post demo '{}' > /dev/null
ok "the demo leaves nothing behind" "is 'not d[\"live\"] and not d[\"parts\"][\"wear\"]'"
post quit '{}' > /dev/null; sleep .7
ok "stops when asked" "! kill -0 $P 2>/dev/null"
[ $bad = 0 ] && { rm -rf "$T"; echo "ALL PASSED"; } || { echo "--- log"; cat $T/log; echo "--- game"; cat $T/game.log; echo FAILED; }
exit $bad
