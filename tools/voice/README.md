# Narrator voice pack

The narrator (`internal/narrator`) can only ever say a finite, known set of sentences
(`narrator.AllLines`, about 2 400 with the species facts). This folder holds the tools
that voice every one of them ahead of time, so the game ships a real recorded voice
instead of the computer's speech synthesis (docs/contract.md §13).

| File | What it does |
|---|---|
| `lines/main.go` | `go run ./tools/voice/lines` prints every sentence as JSON `[{id, text, kind}]` (`-compact`, `-stats`). |
| `generate.mjs` | Voices the lines through OpenRouter and writes `web/voice/<id>.ogg` + `web/voice/manifest.json`. Node 22, no dependencies. |
| `generate.test.mjs` | `node --test tools/voice/*.test.mjs`: runs the generator against a local fake of the API. |
| `samples/` | Output of `--sample` (git-ignored). |

A line's **id** is the first 16 hex characters of the SHA-256 of its exact UTF-8 text.
The engine sends only the text (`proto.Narration.Text`); the client hashes it the same
way and plays `web/voice/<id>.ogg` if the manifest lists it, else falls back to speech
synthesis for that line. Changing a sentence by one character changes its id, so the
next run of the generator voices just the new or edited lines.

## Making the pack

You need an OpenRouter key (https://openrouter.ai/keys). Put it in the repo-root `.env`
(already git-ignored) or the environment; the script never prints it.

```sh
echo 'OPENROUTER_API_KEY=sk-or-...' >> .env

node tools/voice/generate.mjs --dry-run     # how many lines, characters, estimated cost
node tools/voice/generate.mjs --sample      # 12 lines × 9 candidate voices → tools/voice/samples/index.html (~$0.15)
node tools/voice/generate.mjs               # the whole pack with the default voice (~$3)
```

Listen to `tools/voice/samples/index.html` and pick a voice; to use another one:
`node tools/voice/generate.mjs --model <model> --voice <voice>`.

The run is **resumable** (clips already in the manifest are skipped; re-run after an
interruption or after editing lines), **paced** (`--rpm`, default 60 requests a minute,
`--concurrency` 3), and **retries** rate limits and server errors with backoff. A bad key
or empty credit stops it at once. Other options: `--limit N` (at most N new clips),
`--only <id,id>` (just these lines), `--force` (re-voice even if present), `--format mp3`,
`--no-ffmpeg`, `--lines file.json`, `--out dir`. `--help` prints the script header.

With ffmpeg installed (it is looked up on PATH and in /opt/homebrew/bin) every clip is
trimmed of leading/trailing silence, loudness-normalised to −18 LUFS (true peak −2 dBTP),
and encoded as Ogg/Opus 32 kbps mono 48 kHz: ~15–20 KB per line, ~40 MB for the pack.
Without ffmpeg the clips are kept as the API returns them (WAV for Gemini: much larger).

## OpenRouter speech API (researched 2026-11-26)

Sources: https://openrouter.ai/docs/guides/overview/multimodal/tts,
https://openrouter.ai/docs/api/api-reference/tts/create-speech, and the public model
list `GET https://openrouter.ai/api/v1/models?output_modalities=speech` (voices and
prices per model; `GET /api/v1/audio/speech/models/<author>/<slug>` gives formats).

- `POST https://openrouter.ai/api/v1/audio/speech`, OpenAI-compatible, `Authorization: Bearer <key>`.
- Body: `model`, `input` (text), `voice` (model-specific id), `instructions` (delivery
  style; honoured by Gemini TTS, OpenAI gpt-4o-mini-tts and Fish Audio, ignored by
  others), `response_format` (`mp3` | `pcm` | `wav`, default `pcm`), optional `speed`,
  `output_delivery` (`stream` default | `url`), `provider` routing.
- Response: the raw audio bytes (no streaming protocol needed; `audio/mpeg`, `audio/wav`,
  or `audio/pcm` = 16-bit little-endian). With `output_delivery: "url"` a JSON
  `{url, expires_at, media_type}`; the script handles both.
- Gemini TTS returns only `wav`/`pcm`; most other models return `mp3`.
- Errors are JSON `{error: {code, message}}`: 400, 401, 402 (credits), 429 (rate limit),
  500/502/503/524/529 (temporary). No published rate limit.
- Billing: most models per input character (`pricing.prompt`); Gemini TTS per token:
  `pricing.prompt` per input token, `pricing.completion` per audio output token
  (25 tokens per second of audio).

**Default: `google/gemini-3.8-flash-tts`, voice `Algenib`.** Gemini 3.8 Flash TTS was
ranked first for text-to-speech on OpenRouter, it follows a natural-language
`instructions` direction (the only practical way to get the murmured, close, unhurried
delivery we want), and it is cheap: $0.50 per million input tokens and $9 per million
audio tokens, about **$3 for the whole pack** (`--dry-run` shows the current estimate
from live prices). Algenib is the voice Google describes as gravelly; male.
`--sample` compares it with Charon, Enceladus, Sadaltager, Iapetus and Umbriel (Gemini),
`en-GB-Harry` (Microsoft MAI Voice 2.1), `gb_oliver_neutral` (Mistral Voxtral) and
`bm_george` (Kokoro). Those last three ignore `instructions`, so they read rather than
murmur.

### Voice direction

Every request carries the same instruction (`STYLE` in `generate.mjs`): an **original**
calm, warm, slightly gravelly older British man; a field naturalist quietly thinking
aloud to himself outdoors; soft and close to the microphone, unhurried, with quiet
delight and gentle wry warmth; never theatrical; read the text exactly as written. It is
never an imitation of a real person, and no real person's name goes into any prompt
or voice choice. (Some providers list stock voices named after celebrities; do not
pick those.)

# The people's voices (docs/contract.md §13b)

Mara, Finn, Professor Alder and June each speak every line of their conversations in
their own recorded voice. Player choices are not voiced. Where there is no clip, the
line is shown as text only: the client never falls back to speech synthesis.

| File | What it does |
|---|---|
| `npclines/main.go` | `go run ./tools/voice/npclines` prints every spoken line as JSON `[{id, speaker, text}]` (`-compact`, `-stats`), from `content.SpokenLines()`. |
| `cast.json` | Who sounds like whom: `speakers.<npc id> = {voice, instructions, speed, alternatives, samples}`, plus the `model` and the `common` direction appended to every person's. |
| `npc.mjs` | The `--npc` mode of `generate.mjs`: writes `web/voice/npc/<speaker>/<id>.ogg` and `web/voice/npc/manifest.json`. |
| `samples/npc/` | Output of `--cast-samples` (git-ignored): `index.html` plays three lines per person in the chosen voice and two alternatives. |

```sh
node tools/voice/generate.mjs --npc --dry-run        # lines per person, estimated cost (~$1.35 for all)
node tools/voice/generate.mjs --npc --cast-samples   # casting page (~$0.11)
node tools/voice/generate.mjs --npc                  # record everything missing (resumable)
node tools/voice/generate.mjs --npc --check          # decode + length + loudness check of every clip
node tools/voice/generate.mjs --npc --redo-outliers  # re-record what --check flags
```

Same API, pacing (`--rpm`, `--concurrency`), retries, ffmpeg conversion (Opus 32 kbps,
silence-trimmed, −18 LUFS) as the narrator. Also `--speaker mara,june`,
`--only <speaker:id,…>`, `--limit N`, `--force`, `--lines file.json`. The narrator's
`web/voice/*.ogg` and `web/voice/manifest.json` are never touched.

**After dialogue edits** just re-run `node tools/voice/generate.mjs --npc`: an edited
sentence has a new id, so only new or changed lines are recorded, and clips for lines
nobody says any more are pruned. `go test ./internal/content` (spoken_test.go) fails if
a line a player can see is not enumerable, e.g. a sentence that carries the player's
name or a free-running number; reword such a sentence so it is a fixed text.

**Re-cast one person**: change their `voice` (or `instructions`) in `cast.json` and
re-run; the manifest remembers a fingerprint of each person's voice and direction, so
all of that person's lines are re-recorded and nobody else's. To start a person
completely afresh, delete `web/voice/npc/<speaker>/` and re-run. Try candidates first
with `--cast-samples --speaker <id>` after editing `alternatives`.

**Add a person**: give them a speaker in `internal/content` (`speakers` in
dialogue.go); `content.SpokenLines()` picks their lines up automatically. Add an entry
to `cast.json` with a voice nobody else uses (not the narrator's Algenib), a
one-paragraph direction (who they are, how they talk, an original voice, never an
imitation of a real person) and three `samples` prefixes, listen with
`--cast-samples --speaker <id>`, then run `--npc`. Lines of a speaker missing from the
cast are skipped with a warning.

Voices of `google/gemini-3.8-flash-tts` (Google's own one-word descriptions): Zephyr
bright, Puck upbeat, Charon informative, Kore firm, Fenrir excitable, Leda youthful,
Orus firm, Aoede breezy, Callirrhoe easy-going, Autonoe bright, Enceladus breathy,
Iapetus clear, Umbriel easy-going, Algieba smooth, Despina smooth, Erinome clear,
Algenib gravelly (narrator), Rasalgethi informative, Laomedeia upbeat, Achernar soft,
Alnilam firm, Schedar even, Gacrux mature, Pulcherrima forward, Achird friendly,
Zubenelgenubi casual, Vindemiatrix gentle, Sadachbia lively, Sadaltager knowledgeable,
Sulafat warm. The list is public: `GET https://openrouter.ai/api/v1/audio/speech/models/google/gemini-3.8-flash-tts`.
