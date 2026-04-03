#!/usr/bin/env bash
set -euo pipefail

ROOT="/home/ubuntu/.openclaw/workspace/dev/blogwatcher"
STYLE="/home/ubuntu/.openclaw/workspace/skills/blogreview/references/audio-digest-style.md"
TTS="/home/ubuntu/.openclaw/workspace/skills/google-tts/scripts/google-tts.js"
BOTBIN="$ROOT/.bin/blogwatcher-bot"
OUTDIR="$ROOT/.generated/audio-digests"
mkdir -p "$OUTDIR" "$ROOT/.bin"

cd "$ROOT"

STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
JSON="$OUTDIR/articles-$STAMP.json"
TEXT="$OUTDIR/digest-$STAMP.txt"
AUDIO="$OUTDIR/digest-$STAMP.ogg"
STATE_DIR="$ROOT/.state"
STATE_FILE="$STATE_DIR/last-audio-digest.json"
mkdir -p "$STATE_DIR"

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

BATCH_KEY=$(python3 - << 'PY' "$JSON"
import hashlib, json, sys
with open(sys.argv[1]) as f:
    arts = json.load(f)
raw = ','.join(str(a['id']) for a in arts)
print(hashlib.sha256(raw.encode('utf-8')).hexdigest())
PY
)

if [ -f "$STATE_FILE" ]; then
  LAST_KEY=$(python3 - << 'PY' "$STATE_FILE"
import json, sys
with open(sys.argv[1]) as f:
    data = json.load(f)
print(data.get('batch_key',''))
PY
)
  if [ "$LAST_KEY" = "$BATCH_KEY" ]; then
    echo "Audio digest for this exact batch was already sent: $BATCH_KEY"
    exit 0
  fi
fi

python3 - << 'PY' "$JSON" "$TEXT"
import json, re, sys
inp, out = sys.argv[1], sys.argv[2]
with open(inp) as f:
    arts = json.load(f)

def simplify(text: str) -> str:
    text = text.replace('\n\n', ' ').replace('\n', ' ')
    text = re.sub(r'/sys/class/gpio', 'устаревший системный интерфейс', text)
    text = re.sub(r'\bTLS\b', 'шифрованное соединение', text)
    text = re.sub(r'\bMTProxy\b', 'прокси для Телеграма', text)
    text = re.sub(r'\bRAG\b', 'поисковой надстройки для языковой модели', text)
    text = re.sub(r'\bAI\b', 'искусственного интеллекта', text)
    text = re.sub(r'\bLLM\b', 'языковой модели', text)
    text = re.sub(r'\beBPF\b', 'низкоуровневому модулю в ядре Linux', text)
    text = re.sub(r'\bQoS\b', 'приоритизации трафика', text)
    text = re.sub(r'\bOpenStack Neutron\b', 'сетевом слое OpenStack', text)
    text = re.sub(r'\bASP\.NET Core\b', 'серверном фреймворке Microsoft для веб-приложений', text)
    text = re.sub(r'\bMaven\b', 'репозиторием Java-зависимостей', text)
    text = re.sub(r'\bTauri\b', 'настольным приложением на веб-технологиях', text)
    text = re.sub(r'\s+', ' ', text).strip()
    return text

def sentence_split(text: str):
    parts = re.split(r'(?<=[\.!?…])\s+', text.strip())
    return [p.strip(' .') for p in parts if p.strip()]

def make_conclusion(annotation: str, idx: int) -> str:
    text = simplify(annotation)
    sents = sentence_split(text)
    candidates = []
    markers = [
        'главный вывод', 'практический вывод', 'это значит', 'это важно', 'поэтому',
        'ключевая мысль', 'итог', 'в результате', 'практически', 'смысл в том',
        'речь идет', 'речь идёт', 'это не', 'важно для', 'полезна тем', 'показывает'
    ]
    for s in sents:
        low = s.lower()
        if any(m in low for m in markers):
            candidates.append(s)
    if not candidates and sents:
        candidates.append(sents[-1])
    if not candidates:
        candidates.append(text[:180])
    core = candidates[0].strip()
    core = re.sub(r'^(статья|автор|авторы|материал)\s+(показывает|показывают|разбирает|разбирают|полезна|полезен)\s*,?\s*', '', core, flags=re.I)
    core = re.sub(r'^(главный вывод здесь такой:|практический вывод в том, что|ключевая мысль в том, что|если сжать смысл до одной мысли, то)\s*', '', core, flags=re.I)
    core = core[:220].rstrip(' ,;:')
    if not core:
        core = 'здесь важен сам практический вывод и его последствия'
    lead_ins = [
        'Главный вывод здесь такой: ',
        'Если сжать смысл до одной мысли, то ',
        'Практически это означает вот что: ',
        'По сути, статья показывает одну важную вещь: ',
        'Ключевая мысль тут в том, что ',
    ]
    lead = lead_ins[idx % len(lead_ins)]
    if not core.endswith(('.', '!', '?', '…')):
        core += '.'
    return lead + core[0].lower() + core[1:] if core and core[0].isupper() else lead + core

intro_templates = {
    'BBCRussian': 'Срочная новость от BBC: «{title}».',
    'Хабрахабр': 'Авторы статьи на Хабре «{title}» рассказывают следующее.',
}

parts = ['Сегодня в аудио-дайджесте пять историй — коротко и по делу.']
for idx, a in enumerate(arts):
    title = a['title'].replace('"', '«').replace("'", '’')
    source = a.get('blog', '') or ''
    intro = intro_templates.get(source, 'Новая история под заголовком «{title}».').format(title=title)
    body = simplify(a['annotation'])
    conclusion = make_conclusion(a['annotation'], idx)
    parts.append(f"{intro} {body} {conclusion}")
parts.append('На этом всё. Полный список статей придёт отдельным сообщением, и их можно будет сразу отметить прочитанными.')
with open(out, 'w') as f:
    f.write('\n\n'.join(parts))
PY

CHUNKDIR=$(mktemp -d)
cleanup() {
  rm -rf "$CHUNKDIR"
}
trap cleanup EXIT

python3 - << 'PY' "$TEXT" "$CHUNKDIR"
import os, sys
MAX_BYTES = 5000
inp, outdir = sys.argv[1], sys.argv[2]
with open(inp, encoding='utf-8') as f:
    paragraphs = [p.strip() for p in f.read().split('\n\n') if p.strip()]

chunks = []
current = []
current_bytes = 0
for paragraph in paragraphs:
    paragraph_bytes = len(paragraph.encode('utf-8'))
    if paragraph_bytes > MAX_BYTES:
        raise SystemExit(f"Paragraph exceeds Google TTS 5000-byte limit: {paragraph_bytes} bytes")
    added_bytes = paragraph_bytes if not current else paragraph_bytes + len('\n\n'.encode('utf-8'))
    if current and current_bytes + added_bytes > MAX_BYTES:
        chunks.append('\n\n'.join(current))
        current = [paragraph]
        current_bytes = paragraph_bytes
    else:
        current.append(paragraph)
        current_bytes += added_bytes
if current:
    chunks.append('\n\n'.join(current))

if not chunks:
    raise SystemExit('No narration chunks produced')

for idx, chunk in enumerate(chunks, start=1):
    path = os.path.join(outdir, f'chunk-{idx:02d}.txt')
    with open(path, 'w', encoding='utf-8') as f:
        f.write(chunk)
    print(f"chunk-{idx:02d}: {len(chunk.encode('utf-8'))} bytes")
PY

rm -f "$AUDIO"
for chunk_text in "$CHUNKDIR"/chunk-*.txt; do
  chunk_audio="${chunk_text%.txt}.ogg"
  node "$TTS" --format ogg --lang ru-RU --dry-run --out "$chunk_audio" --text "$(cat "$chunk_text")"
  cat "$chunk_audio" >> "$AUDIO"
done

# Always rebuild the delivery helper so cron does not use a stale binary.
/usr/bin/go build -o "$BOTBIN" ./cmd/blogwatcher-bot

SEND_LOG="$OUTDIR/send-$STAMP.log"
if ! "$BOTBIN" send-audio-digest --audio "$AUDIO" --articles-json "$JSON" >"$SEND_LOG" 2>&1; then
  echo "send-audio-digest failed; see $SEND_LOG" >&2
  cat "$SEND_LOG" >&2 || true
  exit 1
fi

python3 - << 'PY' "$JSON" "$STATE_FILE" "$BATCH_KEY" "$STAMP"
import json, sys
articles_path, state_path, batch_key, stamp = sys.argv[1:5]
with open(articles_path) as f:
    arts = json.load(f)
state = {
    'batch_key': batch_key,
    'sent_at': stamp,
    'article_ids': [a['id'] for a in arts],
}
with open(state_path, 'w') as f:
    json.dump(state, f, ensure_ascii=False, indent=2)
PY

for article_id in $(python3 - << 'PY' "$JSON"
import json, sys
with open(sys.argv[1]) as f:
    arts = json.load(f)
for a in arts:
    print(a['id'])
PY
); do
  /home/ubuntu/.local/bin/blogwatcher read "$article_id" >/dev/null
done

echo "Sent audio digest and marked articles read: $AUDIO"
