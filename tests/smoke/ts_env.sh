# Usage: tests/smoke/ts_env.sh fresh|restart <turnstile secret>   (an empty secret turns Turnstile off)
# Local gophish (new build) on a copy of the legacy fixture, Turnstile with Cloudflare test keys.
set -u
MODE=$1; SECRET=${2:-}
SITE=${SECRET:+1x00000000000000000000AA}
W=/tmp/gp-ts
REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
pkill -x gophish 2>/dev/null; sleep 1
if [ "$MODE" = fresh ]; then
  pkill -f 'sink.py /tmp/gp-ts' 2>/dev/null
  rm -rf "$W"; mkdir -p "$W"
  cd "$REPO"
  cp -r db templates static VERSION "$W"/ 2>/dev/null
  (export PATH=$HOME/.local/go/bin:$PATH; CGO_ENABLED=1 go build -o "$W/gophish" . 2>/dev/null) || { echo BUILD FAILED; exit 1; }
  cp models/legacydata/legacy_v0.12.1.db "$W/gophish.db"
  cp tests/smoke/sink.py "$W/sink.py"
  (cd "$W" && setsid nohup python3 sink.py /tmp/gp-ts/mail 1025 > sink.log 2>&1 < /dev/null &)
fi
cat > "$W/config.json" <<EOF
{
  "admin_server": {"listen_url": "127.0.0.1:3399", "use_tls": true,
    "cert_path": "gophish_admin.crt", "key_path": "gophish_admin.key", "trusted_origins": []},
  "phish_server": {"listen_url": "127.0.0.1:8199", "use_tls": false,
    "cert_path": "example.crt", "key_path": "example.key"},
  "db_name": "sqlite3", "db_path": "gophish.db", "migrations_prefix": "db/db_",
  "contact_address": "", "logging": {"filename": "", "level": ""},
  "turnstile": {"site_key": "$SITE", "secret_key": "$SECRET"}
}
EOF
(cd "$W" && setsid nohup ./gophish > "gophish-$MODE.log" 2>&1 < /dev/null &)
for i in $(seq 1 30); do ss -ltn | grep -q ':8199 ' && ss -ltn | grep -q ':3399 ' && break; sleep 1; done
sleep 1
ss -ltn | grep -E ':(3399|8199|1025) '
grep -E 'goose|migrat|OK |password|rror|Starting' "$W/gophish-$MODE.log" | sed -E 's/(the password )[^ "]+/\1<w temp_pw.txt>/' | head -20
grep -oE 'the password [^ "]+' "$W/gophish-$MODE.log" | awk '{print $3}' > "$W/temp_pw.txt"
if grep -q 'level=fatal' "$W/gophish-$MODE.log" || ! pgrep -x gophish >/dev/null; then echo "START FAILED"; grep fatal "$W/gophish-$MODE.log"; exit 1; fi
echo "START OK"
