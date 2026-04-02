#!/usr/bin/env bash
set -euo pipefail

ROOT="/home/ubuntu/.openclaw/workspace/dev/blogwatcher"
STYLE="/home/ubuntu/.openclaw/workspace/skills/blogreview/references/audio-digest-style.md"
TTS="/home/ubuntu/.openclaw/workspace/skills/google-tts/scripts/google-tts.js"
BOTBIN="$ROOT/.bin/blogwatcher-bot"
OUTDIR="$ROOT/.generated/audio-digests"
mkdir -p "$OUTDIR" "$ROOT/.bin"

cd "$ROOT"

JSON="$OUTDIR/articles-$(date -u +%Y%m%dT%H%M%SZ).json"
TEXT="$OUTDIR/digest-$(date -u +%Y%m%dT%H%M%SZ).txt"
AUDIO="$OUTDIR/digest-$(date -u +%Y%m%dT%H%M%SZ).ogg"

/home/ubuntu/.local/bin/blogwatcher articles --json --sort-by-score > /tmp/blogwatcher_articles.json
python3 - << 'PY' "$JSON"
import json, sys
out = sys.argv[1]
with open('/tmp/blogwatcher_articles.json') as f:
    arts = json.load(f)
sel = [a for a in arts if (not a.get('read')) and (a.get('ai_annotation') or '').strip() and (a.get('assistant_score') or 0) >= 7 and not a.get('user_score')][:5]
res = []
for a in sel:
    res.append({
        'id': a['id'],
        'title': a['title'],
        'url': a['url'],
        'score': a.get('assistant_score') or 0,
        'annotation': a.get('ai_annotation','').strip(),
    })
with open(out,'w') as f:
    json.dump(res,f,ensure_ascii=False,indent=2)
print(len(res))
PY
COUNT=$(python3 - << 'PY' "$JSON"
import json,sys
with open(sys.argv[1]) as f: print(len(json.load(f)))
PY
)

if [ "$COUNT" -lt 5 ]; then
  echo "Not enough annotated unread high-score articles: $COUNT"
  exit 0
fi

python3 - << 'PY' "$JSON" "$TEXT"
import json, sys
inp, out = sys.argv[1], sys.argv[2]
with open(inp) as f:
    arts = json.load(f)
openers = [
    "Сегодня пять историй — коротко и по делу.",
    "Сегодня в дайджесте пять заметных историй — в основном про инфраструктуру, безопасность и AI.",
]
transitions = ["Отдельная история —", "Следующее —", "А тем временем,", "Ещё одно:", "И под конец —"]
parts = [openers[1]]
for i, a in enumerate(arts):
    ann = a['annotation'].replace('\n\n', ' ').replace('\n', ' ').strip()
    parts.append(f"{transitions[i]} {ann}")
parts.append("На этом всё — полный список статей отправлен отдельно, и их можно сразу отметить прочитанными.")
with open(out, 'w') as f:
    f.write('\n\n'.join(parts))
PY

node "$TTS" --format ogg --lang ru-RU --dry-run --out "$AUDIO" --text "$(cat "$TEXT")"

if [ ! -x "$BOTBIN" ]; then
  /usr/bin/go build -o "$BOTBIN" ./cmd/blogwatcher-bot
fi

"$BOTBIN" send-audio-digest --audio "$AUDIO" --articles-json "$JSON"
echo "Sent audio digest: $AUDIO"
