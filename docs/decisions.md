# Decisions

Choices made while building, with the reason. The ones marked **default** were not discussed beforehand: they are
what seemed right, and any of them can be changed. Newest last.

## Agreed in discussion

1. **MCP plus our own rules.** Tool servers speak MCP; the class of each tool comes from Athena's policy file, never
   from the server. An unknown tool is denied.
2. **Three permission layers** (server capability, the gate in `core`, you and the audit log) and **five classes**
   (read, write, act, communicate, remember).
3. **Go** for `core` and the services; **Svelte** (plain, with Vite) for the UI.
4. **Runs on Docker alone**, bringing its own data services in the `deps` profile; in a cluster it uses shared
   platform services instead. The code never knows which.
5. **One user**, but every row has an owner.
6. **Turns run in the background** and survive a closed browser; waiting turns survive a restart.
7. **SSE** for turn events, plain POSTs for the rest (WebSocket only for voice later).
8. **Memory auto-recall** before each turn plus a search tool.
9. **mcp-web:** search and fetch with an SSRF guard, no headless browser, PDFs only noted.
10. **mcp-sources** is its own server (Wikipedia, arXiv, GitHub), split out of mcp-web: fixed API hosts only.
11. **mcp-everyday:** MET Norway for weather everywhere (it is global, so Open-Meteo was dropped), Kartverket and
    Nominatim for places, Entur, Norges Bank, time and holidays, a calculator, Bring only with a key.
12. **memory in Go.** Embeddings come from an external OpenAI-compatible `/v1/embeddings` service, so there is no
    Python need. Python waits for voice.
13. **mcp-sandbox** is on the map, to be defined later.

## Defaults chosen while building

### core

14. **default** The user is named by `OWNER` (default `owner`). There is no login inside Athena: the gate in front
    does sign-in and adds `API_TOKEN` as a bearer token; core trusts requests that carry it.
15. **default** No policy file means every tool is denied (core still starts). The file is re-read when it
    changes (checked every 30 s); a broken edit keeps the last good policy and is logged.
16. **default** A new message while a turn is **running** is refused (409). A new message while a turn **waits**
    for approval supersedes it: its waiting calls are dropped and get a "did not run" result, so the history stays
    whole.
17. **default** Answering an approval after its turn was cancelled records the answer and runs nothing.
18. **default** A tool call left without a result by a crash gets a placeholder result when the turn resumes; the
    model API refuses a history with an unanswered call otherwise.
19. **default** Limits: 8 model rounds per turn (the last round gets no tools and must answer), 30 tool calls per
    minute per conversation, 30 000 characters per tool result, 90 s per tool call.
20. **default** Memory recall runs once when a turn starts or resumes and is kept for all its rounds, top 5 above the memory service's threshold, with an
    8 s timeout. If memory is down, the turn goes on without it and says so in the status line.
21. **default** Standing permissions ("always") do not expire unless the API call sets `expires_in_days`. They are
    listed and can be withdrawn under Settings. "This conversation" ends with the conversation.
22. **default** Turn events stay in memory for 30 minutes after a turn ends (at most 2000 per turn). After a
    restart, a finished turn's stream closes at once from the database.
23. **default** The conversation title is the first message, cut at 60 characters; it can be renamed.
24. **default** History sent to the model: the last 40 messages (`HISTORY_MESSAGES`). Since 72: everything since the
    last compaction.
25. **default** Tool names are `<server>__<tool>`, with the server name from `TOOL_SERVERS`.
26. **default** The user a call is made for travels to tool servers in the header `X-Athena-Subject`. Servers with
    per-user data (memory, notes) use it, and trust it only from a caller that has a token.

### Jobs and reminders

27. **default** A job runs in a new conversation each time, as principal `job:<name>`. The example policy lets
    jobs do `read` and `remember` on their own; anything else is queued in Approvals and you are notified.
28. **default** A job's result is stored as a notification and mailed (when `NOTIFY_URL` is set) by core itself,
    not through a tool call, so it needs no approval. The model can only send mail through `notify__send`, which
    goes through the gate.
29. **default** Schedules are five-field cron (`@hourly`, `@daily`, `@weekly`, `@monthly` too), in `TIME_ZONE`.
    Runs missed while core was down are not caught up.
30. **default** Notes and reminders are their own server, `mcp-notes` (class write, except reading). A reminder is
    delivered by core: every minute it claims the due reminders (each is handed out once), stores a notification
    and mails it.

### Services

31. **default** **memory**: the tenant is the caller (from its token), the subject is the user. An item that is
    more than 0.92 similar to an existing one replaces it instead of adding a copy. Recall threshold 0.45. Without
    Qdrant or an embedder it falls back to word search in Postgres. Items that could not be embedded (the embedder
    asleep) are embedded later by a background loop. A different embedding size than the collection's is refused:
    a new model needs a new collection and `POST /v1/reindex`.
32. **default** **notify** sends only to recipients named in its own configuration (`RECIPIENTS=owner=...`), at most
    20 messages an hour. Without `SMTP_HOST` it is a dry run that only logs, so a fresh install cannot mail anyone.
33. **default** **mcp-cluster-act** restarts by deleting the pods of a listed target (its controller makes new
    ones). Nothing in the manifests changes, so GitOps tools have nothing to revert. At most one restart per target
    every 2 minutes. GPU acquire and release go through the arbiter, for listed consumers only, up to `max_ttl`.
34. **default** The cluster servers use plain REST against the Kubernetes API instead of client-go: a handful of
    calls, a much smaller binary.
35. **default** Untrusted (tainting) tools in the example policy: `web__*`, `sources__*` (text written by others),
    `cluster__logs`. `everyday__*` does not taint: it returns structured data from fixed public APIs; its free-text
    fields are named `quoted_*`.
36. **default** mcp-web reports search engines that did not answer, so an empty result is not read as "nothing
    exists".

### UI

37. **default** Hash routing (`#/chat/<id>`), so the static server needs no rewrites.
38. **default** Remote images in answers are links until you press "Load images" for that answer. Raw HTML from
    the model is shown as text. CSP allows only Athena's own scripts and styles.
39. **default** Interface text goes through `t()` with English as the key; Norwegian is added by filling one
    dictionary. Only English is offered for now.
40. **default** A web app manifest is there now; push notifications come with the proactive step on phones. While
    the tab is open but hidden, notifications show as browser notifications if you allow it.

### Running it

41. **default** Every Go image is distroless static, non-root, read-only root file system, all capabilities
    dropped. Health checks run the binary itself (`/app health`), since there is no shell.
42. **default** Compose: one Postgres with three databases (core `athena`, `memory`, `notes`); the gate is the only
    published port, on `127.0.0.1:8080` by default. The standalone gate uses nginx basic auth with the password
    from `.env`.
43. **default** The small Go services stay on (a few MB of memory each); scale-to-zero is for models, where it
    matters.
44. **default** Images are pinned by tag and digest. The optional llama.cpp image is pinned by digest only (its
    tags are build numbers).
45. **default** Neo4j is not used yet: it comes when a real use needs relations.

### Models and the UI (later)

46. **One model at a time** (agreed). Only one LLM runs on the GPU; a second big model next to a partly offloaded
    one starves it of memory and CPU. So the model choice is global, not per conversation: the picker in the chat
    sets the one model all of Athena uses (`PUT /api/models/active`, stored as a setting), and every model call
    reads it, so a switch applies from the next step on. The model server swaps models; core never needs two.
47. **default** The picker offers only the models of the endpoints in `MODEL_SWITCH_ENDPOINTS` (default
    `primary`), so a fallback server is never chosen by hand. On kratos there is no fallback at all.
48. **default** `GET /api/stats` gives the numbers the UI shows everywhere: turns, tokens, tool calls per day for
    14 days, gate decisions, tool and model use for 7 days, waiting approvals, jobs, permissions, audit size.
49. **default** The UI follows a warm, quiet style: neutral surfaces, one sage accent, mono uppercase labels for
    data, a serif for headings (Geist, Geist Mono, Instrument Serif, served by Athena itself). No emoji; icons
    are inline line drawings. Side rail on laptops, an icon rail on tablets, a tab bar with a More sheet on phones.

### Attachments (later)

50. **Attachments count as outside text** (agreed). A message with files taints its conversation, like a web page:
    acts and messages ask again from then on. Their text reaches the model inside `<untrusted>` like tool results.
51. **default** Files are their own service, `files`, with its own database, like memory and notes. At upload it
    reads the text out once (plain text and code in UTF-8, UTF-16 or Latin-1; PDF text layers; Word, PowerPoint,
    Excel and OpenDocument text) and makes a JPEG preview of an image, at most 1536 px on the long side and turned
    upright by its EXIF orientation. The original is kept. Up to 20 MB a file (`MAX_FILE_MB`), 2 GB per user
    (`QUOTA_MB`). A scanned PDF keeps only the text it has, with a note; HEIC and archives are stored, not read.
52. **default** Only PNG, JPEG, GIF and WebP are ever shown in the page. Every other file, HTML and SVG included, is
    sent as a download with `nosniff` and a sandbox CSP, so an upload can never run in Athena's origin.
53. **default** What the model sees of attachments: the newest message's files up to 20 000 characters each and
    60 000 together, older messages' files 4 000 each (the whole history goes to the model every round). The rest is
    read with `files__read` and searched with `files__find`. The 4 newest images in the history are sent as images,
    to models listed in `VISION_MODELS` only; others get the file's name and a note that they cannot see it.
54. **default** At most 10 files per message. A file taken out of the message before sending is deleted. Files stay
    when a conversation is archived; there is no file list in the UI yet.
55. **default** The prompt is laid out for the model server's prompt cache: the system prompt holds only what stays
    the same (the date, not the time), and what changes every turn (the time, recalled memories, the "has read
    outside text" note) is a `<context>` block before the newest user message. The server then reads only the new
    end of a conversation instead of all of it every turn (reading a prompt is the slow part when the model's
    experts are in RAM).

### Speech (later)

56. **Speech plays in the browser first** (agreed), and later also from kratos itself to a Bluetooth speaker. Over
    Bluetooth, the browser path plays wherever the phone or laptop sends its sound.
57. **default** Text to speech is its own service, `speech`: Piper voices behind an OpenAI-compatible
    `/v1/audio/speech`, so core works with any such server (`TTS_URL`). It is the one part in Python (Piper is
    Python and GPL-3.0). The image holds three voices, checked by sha256 at build: `no_NO-talesyntese-medium`
    (default Norwegian), `no_NO-nvcc-medium` (ten speakers) and `en_GB-cori-high` (default English). It picks
    Norwegian or English from the text itself. It runs on the CPU (about 50 times faster than real time for the
    medium voices) and needs no network.
58. **default** Core turns the answer's markdown into speakable text (code blocks and link targets left out, list
    items and table rows as sentences) and makes the audio a piece of whole sentences at a time
    (`GET /api/messages/{id}/speech?part=n`, a short first piece), so playing starts at once and the next piece
    loads while one plays. Voices and speed are one setting for all devices (Settings); "read new answers aloud"
    is per device. A browser only plays sound after you have touched the page, so it can refuse to start reading
    by itself; the answer's play button always works.
59. **Answers can be read aloud on another machine** (asked for): the page offers "This device" and each connected
    speaker. A speaker is `athena-speaker` on a machine with a loudspeaker; it connects out to Athena
    (`GET /api/speakers/{name}/jobs`, an event stream) and waits, so nothing has to reach that machine. On "play",
    core sends it a job and it fetches the audio a piece at a time, like the browser does, and reports what it
    plays. The choice of speaker and "read new answers aloud" are per device.
60. **default** Programs for other machines (`athena-speaker`, later `athena-live`) are built with Docker as plain
    static binaries (`scripts/clients <dir>`) and sign in like the browser: `ATHENA_URL` with basic sign-in at the
    gate (`ATHENA_USER`, `ATHENA_PASSWORD`), or `ATHENA_TOKEN`.
61. **default** Live mode is built on the normal API: a spoken message carries `voice: true` and what the camera saw
    (`seen`, at most 500 characters); both are stored with the message and go into the newest message's context
    block, which tells the model to answer in a few plain spoken sentences. `POST /api/speech` speaks any text
    (live mode reads an answer sentence by sentence as it streams in).
62. **The volume of a speaker is set from the page** (asked for): next to the speaker choice in the chat, and under
    Settings, Speakers. Core sends the speaker a volume job; athena-speaker sets its output with `wpctl` (PipeWire)
    and reports volume and mute with what it plays, and every 15 s, so a change on the speaker itself shows too.
63. **English is spoken by Kokoro** (asked for: a more natural voice that is still fast). Kokoro (82M parameters,
    Apache 2.0, kokoro-onnx on the CPU) makes a sentence in about 0.7 s, five times faster than it is spoken, and is
    the default English voice (`kokoro-af_heart`); Settings offers 15 of its best English voices. It has no Norwegian,
    so Norwegian stays with Piper. Measured and not chosen (2026-11-16): Chatterbox Multilingual on the CPU is 3 to 5
    times slower than real time, and with its own voice its Norwegian sounded Swedish; realistic Norwegian waits for
    Chatterbox (a Norwegian fine-tune) on the GPU.
64. **default** A mail tool call in a dry run (no mail server) answers "NOT SENT" in words, so the model cannot
    report it as sent.
65. **Live mode runs in the browser too** (asked for: Athena on any device, the client thin). The chat has a live
    button; the page listens, speaks and sees like `athena-live`, with the same rules (wake word "Athena", 15 s of
    follow-up, "stopp" or an open palm to stop, yes or no and thumbs up or down for approvals). The browser only
    records and plays: it finds speech by loudness and sends each stretch as a WAV to `POST /api/transcribe`, and a
    small camera picture (320 px JPEG) a few times a second to `POST /api/camera`. All models run on the server:
    speech to text is whisper.cpp (Whisper small) inside the speech service, started on 127.0.0.1 because it has no
    sign-in of its own; pose and gestures are the `pose` service (MediaPipe, the same models and rules as the
    camera page). Neither keeps the audio or the pictures. The browser's own echo cancellation is on, and live mode
    still drops its own voice by timing and words. Browsers allow the microphone and camera only on https pages.
66. **default** The chat's side panels can be hidden, per device: the conversation list (its button in the chat's
    header), and focus, which hides the menu as well. Leaving the chat or opening another conversation ends live mode.
67. **default** Live mode's speech finder learns the background all the time: the quietest 100 ms of the last 3 s.
    A steady noise (a fan, a hum, a microphone the browser turns up) became "speech" before and held the finder on
    for 15 s; now it is background within 3 s. The live panel shows the microphone's level, lets you pick the
    microphone, says when the browser holds sound back until the page is touched, and shows for a moment what it
    heard without the name (not sent).

### Reasoning effort (later)

68. **The reasoning effort is picked per conversation** (asked for: a quick chat and a hard question want different
    amounts of thinking). The chat has a picker next to the model with the whole range the chat template knows: none,
    minimal, low, medium, high, xhigh, max, and auto. It is stored with the conversation (`reasoning`, set with
    `PATCH /api/sessions/{id}` or when the conversation is made) and applies from the next model call on, so a
    change reaches a running answer's next round. Core sends it as `chat_template_kwargs.reasoning_effort`, to the
    models in `REASONING_MODELS` only; the picker shows only for those. Auto is `REASONING_DEFAULT`, low unless set
    (asked for), because a chat template's own default is often high and makes every answer slow to start; jobs
    get it too. `template` leaves the effort to the chat template. The effort each call used is in the audit log.
69. **One sidebar, as in Claude** (asked for). The conversations moved out of their own pane into the main
    sidebar, under the menu: New chat, the pages, then the conversations with search, then the system line. The
    sidebar folds to icons (per device), which replaces 66's two toggles (conversation list and focus). On phones
    the sidebar is a drawer opened from the menu button at the top left, instead of the tab bar and its More sheet.
70. **Models name their own reasoning levels** (asked for: Qwen4 takes only off, low, high, xhigh, and its chat
    template fails on any other). A conversation picks on one scale (none ... max, 68); `REASONING_MODELS` may list
    a model's own levels least to most (`qwen4=off|low|high|xhigh`, off standing for none), and core sends the
    level nearest the pick, a tie going to the lower. The picker shows the current model's levels, and auto shows
    what REASONING_DEFAULT becomes for it. A model listed without levels takes the whole scale, as before.
71. **tok/s is the generation speed** (asked for: it read low). It was the answer's tokens over the whole turn, so
    reading the prompt, loading the model, queueing and tool calls all counted. Now each model call records the
    tokens it generated and the time it spent generating them, from the server's own `timings` (llama.cpp sends
    `predicted_n` and `predicted_ms` in the last chunk) or, from servers that send none, measured on the stream
    from the first generated token to the last. A turn sums its calls (`gen_tokens`, `gen_ms`); thinking tokens
    count, since the model generates them too. The duration next to it stays the whole turn. Turns from before
    show no tok/s.
72. **Context meter and compaction, as in Claude** (asked for). The chat header shows how much context the last model
    call used (its prompt and answer tokens) of what the current model gets, with a bar. The limit comes from the
    server's model list (`context_length`, vLLM's `max_model_len`, or `meta.<server>.context_length`, which
    llama-swap fills from a model's metadata), or `CONTEXT_LIMITS` for servers that do not say. Compacting makes
    the model write a summary of the conversation (no tools, no thinking, at most a tenth of the context and 8k
    tokens); from then on the summary is in the system prompt, marked as data where it came from tools, and stands
    in for the messages before it. The messages stay in the database and on screen, under a divider that opens the
    summary. It happens by hand (the header's button, `POST /api/sessions/{id}/compact`) or by itself before a
    model call once the last call used `AUTO_COMPACT` percent of the limit (default 90): then everything before
    the turn's own message is summarized and the turn goes on. A server that refuses a prompt as too long gets
    the same, once per turn. With compaction there is no need to cut the history at 40 messages (24), and a
    history that only grows at its end also keeps the prompt cache warm (55), where a sliding window rewrote it
    every turn.
73. **Conversations can be deleted** (asked for). The bin on a conversation in the sidebar (on hover; always shown
    on touch screens) and in the chat header deletes it for good: its messages, turns, tool calls and approvals. A
    turn that runs in it is cancelled first. The audit log keeps what happened, as for archiving, which the header
    offered before and which only hid a conversation. Files attached in it stay (54).
74. **Slash commands, as in Claude Code** (asked for). A message that starts with `/name` and names a command runs it
    instead of being sent; any other text that starts with a slash (a path) is sent as it is. Typing `/` opens a
    list under the box that filters as you type: arrows move, Tab writes the command out for its text, Enter runs
    one that needs none. Once the name is written, a hint over the box says what the command takes and does while
    its text is typed; `/model` and `/reasoning` list the models and levels that fit what is typed instead (Enter
    or a click picks one; Enter with nothing typed after the name runs the command itself). Built in: help, new (clear), compact [what to keep], context, usage, retry, stop, rename,
    export (Markdown), delete, model [name], reasoning (think) [level], remember, memory [search], remind, job
    [prompt], live, speak, status. What a command shows (help, context, usage, status, model, reasoning) is a card
    in the chat that is not part of the conversation and goes when another one opens. `/retry` deletes the last
    answer with its tool calls and answers the last message again (`POST /api/sessions/{id}/retry`); `/compact`
    takes what the summary should keep in particular; `/remember` stores the text as written, without the model;
    `/remind` asks the model, which knows the time and has the reminder tool. The user's own commands are made in
    Settings (`GET` and `PUT /api/commands`, kept per user in settings): `/name` sends the prompt with `$ARGS`
    replaced by the text after the name, or that text at the end. A built-in name wins over the user's own.
