#!/bin/bash
# Uses the native window on a virtual screen and takes pictures. window.sh <picture folder>
# Needs xvfb, openbox, xdotool, imagemagick, dbus, x11-utils, curl, python3 and the internet (it installs the real MSCLoader).
cd "$(dirname "$0")/.."; export T=$(mktemp -d) PICS=${1:-/tmp}; mkdir -p $T/run $T/bin; chmod 700 $T/run
export HOME=$T XDG_RUNTIME_DIR=$T/run GSK_RENDERER=cairo GDK_BACKEND=x11 LIBGL_ALWAYS_SOFTWARE=1 G_DEBUG=fatal-criticals
unset XDG_CONFIG_HOME XDG_DATA_HOME XDG_CACHE_HOME WAYLAND_DISPLAY
export GAME="$T/.local/share/Steam/steamapps/common/My Winter Car"; mkdir -p "$GAME/mywintercar_Data/Managed"
python3 -c "
import struct,sys; open(sys.argv[1],'wb').write(b'MZ'+b'\0'*0x3A+struct.pack('<I',0x80)+b'\0'*0x40+b'PE\0\0'+struct.pack('<H',0x8664)+b'\0'*200)" "$GAME/mywintercar.exe"
./install.sh >/dev/null
printf "#!/bin/sh\necho browser \$1 >> $T/browser\n" > $T/bin/xdg-open; chmod +x $T/bin/xdg-open; export PATH=$T/bin:$PATH
# A session bus without services, so that no desktop settings get in the way.
echo "<busconfig><type>session</type><listen>unix:tmpdir=/tmp</listen><policy context=\"default\"><allow send_destination=\"*\" eavesdrop=\"true\"/><allow eavesdrop=\"true\"/><allow own=\"*\"/></policy></busconfig>" > $T/bus.conf
cat > $T/steps.sh <<'S'
B=$HOME/.local/bin/kojelauta; U=http://127.0.0.1:8808; bad=0
ok(){ if eval "$2"; then echo "ok    $1"; else echo "FAIL  $1"; import -window root $PICS/fail-$((++n)).png; bad=1; fi; }
pic(){ import -window root $PICS/$1.png; }
status(){ curl -s --noproxy '*' $U/api/status | python3 -c "import json,sys; d=json.load(sys.stdin); sys.exit(0 if ($1) else 1)" 2>/dev/null; }
soon(){ for i in $(seq ${2:-60}); do status "$1" && return 0; sleep .2; done; return 1; }
click(){ xdotool mousemove $1 $2 click 1; sleep ${3:-1}; }
windows(){ pgrep -fc "^kojelauta-window"; }
start(){ $B > $HOME/log 2>&1 </dev/null & P=$!; for i in $(seq 50); do W=$(xdotool search --onlyvisible --name "^Kojelauta$" 2>/dev/null | tail -1); [ -n "$W" ] && break; sleep .1; done; sleep 1.2; xdotool windowsize $W 900 900 windowmove $W 40 20; sleep 1; }
# The colour of one point, as rrggbb.
colour(){ import -window root -crop 1x1+$1+$2 -depth 8 txt:- | grep -oE '#[0-9A-F]{6}' | head -1 | tr -d '#' | tr A-F a-f; }
light(){ import -window root -crop 6x6+48+700 -colorspace gray -format "%[fx:int(mean*100)]" info:; }
choose(){ click 878 86 .8; xdotool key Home; for i in $(seq $1); do xdotool key Down; done; sleep .3; xdotool key Return; sleep 1; }
closed(){ for i in $(seq 30); do kill -0 $1 2>/dev/null || return 0; sleep .1; done; return 1; }
openbox 2>/dev/null & sleep 1
start
ok "the window opens" "[ -n \"$W\" ] && status 'True'"
ok "its class matches the menu entry" "xprop -id $W WM_CLASS | grep -q kojelauta"
pic setup
$B </dev/null >/dev/null 2>&1; ok "a second start only shows the first" "[ \$? = 0 ] && [ $(windows) = 1 ]"
click 135 333 .2; pic working
ok "the Set up button installs MSCLoader and the mod" "soon '[g[\"on\"] for g in d[\"games\"] if \"Winter\" in g[\"title\"]]==[True]' 300 && grep -q mywintercar_Data '$GAME/doorstop_config.ini' && [ -f '$GAME/Mods/Kojelauta.dll' ]"
sleep 1; pic ready
click 618 86; click 760 146 2; ok "the Winter demo button" "status 'd[\"demo\"]==\"mwc\"'"
pic dashboard; ok "the gauges are green in winter" "[ \"$(colour 100 520)\" = 0a1012 ]"
xdotool key F11; sleep 1.5; pic fullscreen; ok "F11 fills the screen with the gauges" "[ \"$(colour 3 3)\" = 0a1012 ] && [ \"$(colour 1270 950)\" = 0a1012 ]"
xdotool key Escape; sleep 1.2; ok "Escape brings the window back" "[ \"$(colour 3 3)\" != 0a1012 ]"
xdotool mousemove 490 420 click --repeat 2 --delay 80 1; sleep 1.5; ok "so does a double click, both ways" "[ \"$(colour 3 3)\" = 0a1012 ]"; xdotool key F11; sleep 1.2
click 758 146; ok "the Stop demo button" "status 'not d[\"demo\"] and not d[\"live\"]'"
ok "the title says what to do" "status 'd[\"title\"]==\"No game running\" and d[\"detail\"]==\"Start My Winter Car and load your save.\"'"
cp $(command -v sleep) $T/bin/mywintercar.exe
$T/bin/mywintercar.exe 60 & R=$!; ok "a game without the launch option is noticed" "soon 'd[\"title\"]==\"My Winter Car is running\" and \"launch option is missing\" in d[\"detail\"]'"; sleep 1.2; pic missing; kill $R
WINEDLLOVERRIDES="d3d11=n;winhttp=n,b" $T/bin/mywintercar.exe 60 & R=$!; ok "with the launch option it waits for data" "soon '\"No data yet\" in d[\"detail\"]'"; kill $R
kill $P; closed $P; start; ok "with a game set up, the dashboard comes first, in its colours" "[ \"$(colour 100 520)\" = 0a1012 ]"
# Both games on the page that was hidden first: every button has to be in its place.
SUMMER="$(dirname "$GAME")/My Summer Car"; mkdir -p "$SUMMER/mysummercar_Data/Managed"; cp "$GAME/mywintercar.exe" "$SUMMER/mysummercar.exe"
click 760 86; sleep 4.5; pic both; ok "both games are listed" "status 'len([g for g in d[\"games\"] if g[\"root\"]])==2'"
click 156 407; ok "the button of the second game is not covered" "soon '[g[\"button\"] for g in d[\"games\"]]==[\"Set up\",\"Add mod\"]'"
click 135 283; click 135 407; ok "both can be set up" "soon '[g[\"on\"] for g in d[\"games\"]]==[True,True]' 300"; sleep 1; pic both2
choose 2; ok "dark by choice" "[ $(light) -lt 35 ] && grep -q dark $HOME/.config/kojelauta/appearance.txt"
choose 1; ok "light by choice" "[ $(light) -gt 80 ]"; choose 2
click 929 30 .3; ok "closing the window stops the program" "closed $P && [ $(windows) = 0 ]"
start; ok "the appearance is remembered" "[ $(light) -lt 35 ]"; ok "with both games, Summer Car comes first" "[ \"$(colour 100 520)\" = 13100e ]"; pic dark
pkill -SEGV -f "^kojelauta-window"; sleep 1; ok "the program survives a crash of the window" "status 'True' && kill -0 $P"
$B </dev/null >/dev/null 2>&1; sleep 1; ok "starting again brings the window back" "[ $(windows) = 1 ] && kill -0 $P"
kill $P; closed $P; sleep .5; ok "the window goes with the program" "[ $(windows) = 0 ]"
python3 -m http.server 8808 >/dev/null 2>&1 & O=$!; sleep 1; $B > $HOME/log 2>&1 </dev/null & P=$!; sleep 2.5; pic error; ok "a port in use is explained in a window" "[ $(windows) = 1 ] && grep -q 'Another program' $HOME/log"; xdotool key Return; ok "and Return closes it" "closed $P"; kill $O; sleep .5
DISPLAY= $B > $HOME/log 2>&1 </dev/null & P=$!; sleep 2; ok "without a screen the browser page opens" "status 'True' && grep -q /setup $HOME/browser"
curl -s --noproxy '*' -X POST -H 'X-Kojelauta: 1' $U/api/quit >/dev/null; ok "its Stop button" "closed $P"
$B run --headless > $HOME/log 2>&1 </dev/null & P=$!; sleep 1; $B </dev/null; sleep 1; ok "a copy without a window can open one" "[ $(windows) = 1 ]"
W=$(xdotool search --name "^Kojelauta$" | tail -1); xdotool windowclose $W; sleep 1; ok "and goes on when that closes" "kill -0 $P && [ $(windows) = 0 ]"; kill $P
exit $bad
S
xvfb-run -a -s "-screen 0 1280x960x24" dbus-run-session --config-file=$T/bus.conf -- bash $T/steps.sh 2>&1 | grep -v "Openbox-Message\|fd limit"
R=${PIPESTATUS[0]}
./install.sh --uninstall >/dev/null
[ ! -e "$GAME/Mods/Kojelauta.dll" ] && [ -e "$GAME/winhttp.dll" ] && [ -z "$(find $T/.local -name '*kojelauta*')" ] && echo "ok    uninstalling leaves only MSCLoader" || { echo "FAIL  uninstalling"; R=1; }
rm -rf "$T"; [ $R = 0 ] && echo "ALL PASSED" || echo FAILED; exit $R
