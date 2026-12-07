<script>
  import { untrack } from 'svelte'
  import { get, post, patch, put, del, stream, upload } from '../lib/api.js'
  import { t } from '../lib/i18n.js'
  import { num, dur, bytes } from '../lib/format.js'
  import { app, go, toast, onOwnerEvent, refreshStats, refreshModels, refreshSessions, layout, handoff } from '../lib/state.svelte.js'
  import { builtins, parse, find, suggest, expand, markdown } from '../lib/commands.js'
  import Icon from '../lib/Icon.svelte'
  import Kpi from '../lib/Kpi.svelte'
  import Answer from './parts/Answer.svelte'
  import ToolCall from './parts/ToolCall.svelte'
  import ApprovalCard from './parts/ApprovalCard.svelte'
  import Attachments from './parts/Attachments.svelte'
  import VolumeControl from './parts/VolumeControl.svelte'
  import { player, speak, stop as stopSpeech, toggleAuto, setTarget, refreshSpeakers } from '../lib/speech.svelte.js'
  import LivePanel from './parts/LivePanel.svelte'
  import { live as voiceMode, start as startLive, stop as stopLive } from '../lib/live/live.svelte.js'

  let canSpeak = $derived(!!app.status?.info?.speech)

  let { id = '' } = $props()

  let data = $state(null) // {session, messages, turns, tool_calls, approvals}
  let input = $state('')
  let sending = $state(false)
  let live = $state(null) // {turn, status, text, detail, recalled, model, round}
  let scroller
  let stop = null
  let reloadTimer
  let picker = $state()
  // files on their way into the next message: {key, name, size, progress, file (when stored), error}
  let pending = $state([])
  let dragging = $state(false)
  // the reasoning effort picked before a new conversation exists; it goes along when the conversation is made
  let draftReasoning = $state('')
  const MAX_FILES = 10
  const MAX_MB = 20

  // the list lives in the sidebar (App); the chat only tells it when a conversation changed
  const loadSessions = refreshSessions

  async function load(sid) {
    if (!sid) {
      data = null
      return
    }
    try {
      data = await get('/sessions/' + sid)
    } catch (e) {
      toast(e.message)
      data = null
      return
    }
    const active = data.turns.findLast((tr) => tr.status === 'running' || tr.status === 'waiting')
    if (active && (!live || live.turn !== active.id)) follow(active.id, active.status)
    scrollDown()
  }

  function reloadSoon() {
    clearTimeout(reloadTimer)
    reloadTimer = setTimeout(() => load(id), 250)
  }

  function follow(turn, status = 'running') {
    if (stop) stop()
    live = { turn, status, text: '', detail: '', recalled: [], model: '', round: 0 }
    stop = stream('/turns/' + turn + '/events', (type, d) => {
      if (!live || live.turn !== turn) return
      switch (type) {
        case 'status':
          live.status = d.status
          live.detail = d.detail || ''
          if (d.model) live.model = d.model
          if (d.round) live.round = d.round
          if (d.status === 'waiting') reloadSoon()
          break
        case 'text':
          live.text += d.delta
          scrollDown()
          break
        case 'text_reset':
          live.text = ''
          break
        case 'waiting_model':
          live.status = 'starting'
          live.detail = t('the model is starting or busy, next try in {s} s', { s: d.seconds })
          break
        case 'recalled':
          live.recalled = d
          break
        case 'compacted':
          reloadSoon()
          break
        case 'tool_call':
        case 'tool_result':
        case 'approval':
        case 'approval_answer':
        case 'tainted':
          if (type === 'approval_answer') live.status = 'running'
          reloadSoon()
          break
        case 'done':
          live = null
          if (player.auto && canSpeak && d?.message_id && !voiceMode.on) speak(d.message_id) // live mode speaks itself
          load(id)
          loadSessions()
          refreshStats()
          break
        case 'error':
          if (d && d.error && d.error !== 'cancelled' && !d.error.startsWith('superseded')) toast(t('The turn failed: {e}', { e: d.error }))
          live = null
          load(id)
          break
      }
    })
  }

  function scrollDown() {
    requestAnimationFrame(() => {
      if (scroller) scroller.scrollTop = scroller.scrollHeight
    })
  }

  function addFiles(list) {
    for (const f of list) {
      if (pending.length >= MAX_FILES) {
        toast(t('At most {n} files per message.', { n: MAX_FILES }))
        break
      }
      if (f.size > MAX_MB * 1024 * 1024) {
        toast(t('{f} is larger than {n} MB.', { f: f.name, n: MAX_MB }))
        continue
      }
      pending.push({ key: crypto.randomUUID(), name: f.name || t('pasted image'), size: f.size, progress: 0, file: null, error: '' })
      const item = pending[pending.length - 1]
      upload(f, (x) => (item.progress = x))
        .then((stored) => (item.file = stored))
        .catch((e) => (item.error = e.message))
    }
  }

  // a file taken out before sending is deleted from the store too
  function removeFile(key) {
    const p = pending.find((x) => x.key === key)
    pending = pending.filter((x) => x.key !== key)
    if (p?.file) del('/files/' + p.file.id).catch(() => {})
  }

  // a screenshot pasted into the box becomes an attachment
  function paste(e) {
    const list = [...(e.clipboardData?.files || [])]
    if (list.length) {
      e.preventDefault()
      addFiles(list)
    }
  }

  function drop(e) {
    e.preventDefault()
    dragging = false
    if (e.dataTransfer?.files?.length) addFiles(e.dataTransfer.files)
  }

  let uploading = $derived(pending.some((p) => !p.file && !p.error))
  let ready = $derived(pending.filter((p) => p.file).map((p) => p.file.id))

  // raw: send the text as it is, even when it starts with a slash (a command's own prompt)
  async function send(text = input.trim(), raw = false) {
    if (!raw && text.startsWith('/') && (await command(text))) return
    if ((!text && !ready.length) || sending || uploading) return
    sending = true
    const files = ready
    try {
      if (files.length) {
        // with files, a new conversation is made first and the message goes to it like any other
        const sid = id || (await post('/sessions', { reasoning: draftReasoning })).session.id
        const r = await post('/sessions/' + sid + '/messages', { text, files })
        input = ''
        pending = []
        draftReasoning = ''
        if (sid !== id) {
          await loadSessions()
          go('chat', sid)
        } else {
          await load(id)
        }
        follow(r.turn_id)
      } else if (!id) {
        const r = await post('/sessions', { text, reasoning: draftReasoning })
        input = ''
        draftReasoning = ''
        await loadSessions()
        go('chat', r.session.id)
        follow(r.turn_id)
      } else {
        const r = await post('/sessions/' + id + '/messages', { text })
        input = ''
        await load(id)
        follow(r.turn_id)
      }
    } catch (e) {
      toast(e.message)
    } finally {
      sending = false
    }
  }

  // live mode: talk with Athena out loud in this conversation (a new one, named "Live" and the time, when none is open)
  async function goLive() {
    stopSpeech()
    try {
      let sid = id
      if (!sid) {
        const now = new Date()
        const stamp = now.toLocaleDateString('sv-SE') + ' ' + now.toTimeString().slice(0, 5)
        sid = (await post('/sessions', { title: 'Live ' + stamp, reasoning: draftReasoning })).session.id
        draftReasoning = ''
      }
      await startLive(sid, {
        camera: !!app.status?.info?.camera,
        onturn: async (turn) => {
          await load(sid)
          follow(turn)
        },
      })
      if (sid !== id) {
        await loadSessions()
        go('chat', sid)
      }
    } catch (e) {
      toast(e.name === 'NotAllowedError' ? t('The browser was not allowed to use the microphone.') : e.message)
    }
  }

  async function cancel() {
    if (!live) return
    try {
      await post('/turns/' + live.turn + '/cancel')
    } catch (e) {
      toast(e.message)
    }
  }

  // one model for all of Athena: switching it here switches it everywhere, and the model server swaps on the next answer
  let switching = $state(false)
  async function pickModel(m) {
    switching = true
    try {
      await put('/models/active', { model: m })
      await refreshModels()
      toast(t('Athena now uses {m} everywhere. The first answer may take a while as the model loads.', { m: m || app.models.default }))
    } catch (e) {
      toast(e.message)
    } finally {
      switching = false
    }
  }

  // the reasoning effort is per conversation: it applies from the next model call on, a running answer included
  async function pickReasoning(effort) {
    if (!data) {
      draftReasoning = effort
      return
    }
    try {
      await patch('/sessions/' + id, { reasoning: effort })
      data.session.reasoning = effort
    } catch (e) {
      toast(e.message)
    }
  }

  async function rename() {
    const title = prompt(t('Name of the conversation'), data.session.title)
    if (title === null) return
    await setTitle(title)
  }

  async function setTitle(title) {
    try {
      await patch('/sessions/' + id, { title })
    } catch (e) {
      toast(e.message)
      return
    }
    load(id)
    loadSessions()
  }

  // ---------- slash commands ----------

  // notes: what a command shows in the chat. They are not part of the conversation and go when it changes.
  let notes = $state([])
  function note(title, body) {
    notes = [...notes, { id: Date.now() + Math.random(), title, body }]
    scrollDown()
  }

  // command runs a slash command and reports whether text was one; text that is not stays a message
  async function command(text) {
    const p = parse(text)
    const c = p && find(p.name, app.commands)
    if (!c) return false
    input = ''
    const a = p.args
    if (c.chat && !id) {
      toast(t('Open a conversation first: /{n} works on one.', { n: c.name }))
      return true
    }
    if (!c.builtin) {
      await send(expand(c.prompt, a), true)
      return true
    }
    switch (c.name) {
      case 'help':
        note('/help', helpText())
        break
      case 'new':
        go('chat')
        break
      case 'compact':
        compact(a, false)
        break
      case 'context':
        note('/context', contextText())
        break
      case 'usage':
        note('/usage', usageText())
        break
      case 'retry':
        await retry()
        break
      case 'stop':
        if (live) cancel()
        else toast(t('Nothing is running.'))
        break
      case 'rename':
        if (a) await setTitle(a)
        else rename()
        break
      case 'export':
        exportChat()
        break
      case 'delete':
        remove()
        break
      case 'model':
        await modelCommand(a)
        break
      case 'reasoning':
        reasoningCommand(a)
        break
      case 'remember':
        await remember(a)
        break
      case 'memory':
        handoff.memoryQuery = a
        go('memory')
        break
      case 'remind':
        if (a) await send(t('Set a reminder for me: {a}. Use the reminder tool, and tell me the exact date and time you set.', { a }), true)
        else toast(t('Write when and what: /remind tomorrow 9 call the dentist'))
        break
      case 'job':
        handoff.jobPrompt = a
        go('jobs')
        break
      case 'live':
        goLive()
        break
      case 'speak':
        toggleAuto()
        toast(player.auto ? t('Reading new answers aloud.') : t('Stopped reading answers aloud.'))
        break
      case 'status':
        await statusNote()
        break
    }
    return true
  }

  const cell = (s) => String(s ?? '').replaceAll('|', '\\|').replaceAll('\n', ' ')

  function helpText() {
    const row = (c) => `| \`/${c.name}${c.args ? ' ' + c.args : ''}\`${(c.aliases || []).map((x) => ' `/' + x + '`').join('')} | ${cell(c.desc)} |`
    let s = `| ${t('Command')} | ${t('Does')} |\n|---|---|\n` + builtins.map(row).join('\n')
    const own = app.commands.filter((c) => !builtins.some((b) => b.name === c.name))
    if (own.length) s += `\n\n**${t('Yours')}** (${t('Settings')})\n\n| ${t('Command')} | ${t('Sends')} |\n|---|---|\n` + own.map((c) => row(find(c.name, app.commands))).join('\n')
    return s + '\n\n' + t('Tab or Enter picks a command from the list as you type. Text that is no command is sent as a message.')
  }

  function contextText() {
    const lines = []
    if (!contextUsed) lines.push(t('Not measured yet: the next answer measures it.'))
    else if (contextLimit) lines.push(t('**Used:** {u} of {l} tokens ({p}%), at the last model call.', { u: num(contextUsed), l: num(contextLimit), p: contextPct }))
    else lines.push(t('**Used:** {u} tokens at the last model call. The model server does not say its limit.', { u: num(contextUsed) }))
    if (contextLimit && app.models.auto_compact) lines.push(t('**Compacts by itself** at {a}%, about {n} tokens.', { a: app.models.auto_compact, n: num(Math.round((contextLimit * app.models.auto_compact) / 100)) }))
    else lines.push(t('**Compacts by itself:** no (/compact does it by hand).'))
    lines.push(data.session.summary
      ? t('**Compacted:** the model gets a summary instead of the messages above the divider ({n} characters).', { n: num(data.session.summary.length) })
      : t('**Compacted:** not yet; the model gets every message.'))
    return lines.join('\n\n')
  }

  function usageText() {
    const tr = data.turns
    const sum = (f) => tr.reduce((n, x) => n + (f(x) || 0), 0)
    const secs = sum((x) => (x.finished_at ? (new Date(x.finished_at) - new Date(x.created_at)) / 1000 : 0))
    const gen = sum((x) => x.gen_tokens), genMs = sum((x) => x.gen_ms)
    const models = [...new Set(tr.map((x) => x.model.replace(/^.*\//, '').replace(/\.gguf$/, '')).filter(Boolean))]
    return [`| | |\n|---|---|`,
      `| ${t('Turns')} | ${tr.length} |`,
      `| ${t('Tokens read')} | ${num(sum((x) => x.tokens_in))} |`,
      `| ${t('Tokens written')} | ${num(sum((x) => x.tokens_out))} |`,
      `| ${t('Tool calls')} | ${data.tool_calls.length} |`,
      `| ${t('Time answering')} | ${dur(secs)} |`,
      `| ${t('Generation speed')} | ${genMs ? (gen / (genMs / 1000)).toFixed(1) + ' tok/s' : '-'} |`,
      `| ${t('Models')} | ${cell(models.join(', ') || '-')} |`].join('\n')
  }

  async function statusNote() {
    let s
    try {
      s = await get('/status')
    } catch (e) {
      toast(e.message)
      return
    }
    const ok = (up) => (up ? t('up') : t('down'))
    const model = app.models.active || app.models.default
    const lines = [`| | |\n|---|---|`,
      `| ${t('Model')} | ${cell(model)} (${currentLoaded ? t('loaded') : t('not loaded: the next answer starts it')}) |`,
      `| ${t('Memory')} | ${ok(s.memory?.up)}${s.memory?.error ? ': ' + cell(s.memory.error) : ''} |`]
    if (s.database) lines.push(`| ${t('Database')} | ${ok(s.database.up)} |`)
    for (const v of s.servers) lines.push(`| ${t('Tools')}: ${cell(v.name)} | ${ok(v.up)}, ${v.tools} ${t('tools')}${v.error ? ': ' + cell(v.error) : ''} |`)
    note('/status', lines.join('\n'))
  }

  async function retry() {
    try {
      const r = await post('/sessions/' + id + '/retry')
      await load(id)
      follow(r.turn_id)
    } catch (e) {
      toast(e.message)
    }
  }

  function exportChat() {
    const url = URL.createObjectURL(new Blob([markdown(data)], { type: 'text/markdown' }))
    const a = document.createElement('a')
    a.href = url
    a.download = (data.session.title || 'conversation').replace(/[^\p{L}\p{N}]+/gu, '-').replace(/^-|-$/g, '').slice(0, 60) + '.md'
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  async function modelCommand(a) {
    if (!a) {
      const list = app.models.switchable ? app.models.models : [{ id: app.models.default, context_length: app.models.default_context_length }]
      note('/model', `| ${t('Model')} | ${t('Context')} | |\n|---|---|---|\n` + list.map((m) =>
        `| ${cell(m.id)}${m.id === (current || app.models.default) ? ' **(' + t('in use') + ')**' : ''} | ${m.context_length ? ktok(m.context_length) : '-'} | ${[m.loaded && t('loaded'), m.vision && t('sees images'), m.id === app.models.default && t('default')].filter(Boolean).join(', ')} |`).join('\n'))
      return
    }
    if (!app.models.switchable) {
      toast(t('This Athena has one model: {m}', { m: app.models.default }))
      return
    }
    const ids = app.models.models.map((m) => m.id)
    const hit = a === 'default' ? app.models.default : ids.includes(a) ? a : ids.filter((m) => m.startsWith(a)).length === 1 ? ids.find((m) => m.startsWith(a)) : ''
    if (!hit) {
      toast(t('No single model matches "{a}". /model lists them.', { a }))
      return
    }
    await pickModel(hit === app.models.default ? '' : hit)
  }

  function reasoningCommand(a) {
    if (!reasoningLevels.length) {
      toast(t('The current model takes no reasoning level.'))
      return
    }
    if (!a) {
      note('/reasoning', t('**Now:** {r}. **This model takes:** {l}, or auto ({x}).', { r: reasoning || t('auto ({l})', { l: reasoningAuto || t('model default') }), l: reasoningLevels.join(', '), x: reasoningAuto || t('model default') }))
      return
    }
    if (a === 'auto') pickReasoning('')
    else if (reasoningLevels.includes(a) || (app.models.reasoning_levels || []).includes(a)) pickReasoning(a)
    else {
      toast(t('"{a}" is not a level: {l} or auto.', { a, l: reasoningLevels.join(', ') }))
      return
    }
    toast(t('Reasoning: {r}', { r: a }))
  }

  async function remember(a) {
    if (!a) {
      toast(t('Write what to remember: /remember I prefer metric units'))
      return
    }
    try {
      const r = await post('/memory/items', { text: a, kind: 'fact' })
      toast(r.replaced ? t('Updated a very similar memory instead of adding a copy.') : t('Remembered.'))
    } catch (e) {
      toast(e.message)
    }
  }

  // the list under the box while a command's name is typed; after the name, the command's hint, and for /model and
  // /reasoning the values that fit what is typed
  let menuIndex = $state(0)
  let menuClosed = $state(false) // Escape closes it until the text no longer starts with a slash
  let menuMoved = $state(false) // arrows were used since the last keystroke
  let hint = $derived.by(() => {
    const m = /^\/([\w-]+)\s([\s\S]*)$/.exec(input)
    const c = m && !menuClosed && find(m[1].toLowerCase(), app.commands)
    return c ? { ...c, typed: m[2] } : null
  })
  let menu = $derived.by(() => {
    const m = /^\/([\w-]*)$/.exec(input)
    if (m) return menuClosed ? [] : suggest(m[1], app.commands)
    if (!hint || /\s/.test(hint.typed.trimEnd())) return []
    const values = hint.name === 'model' && app.models.switchable
      ? [{ value: 'default', desc: app.models.default }, ...app.models.models.map((x) => ({ value: x.id,
          desc: [x.context_length && ktok(x.context_length), x.loaded && t('loaded'), x.vision && t('sees images')].filter(Boolean).join(', ') }))]
      : hint.name === 'reasoning' && reasoningLevels.length
        ? [...reasoningLevels, 'auto'].map((v) => ({ value: v, desc: v === (reasoning || 'auto') ? t('now') : v === 'auto' ? reasoningAuto || t('model default') : '' }))
        : []
    const p = hint.typed.trim().toLowerCase()
    return values.filter((v) => v.value.startsWith(p)).map((v) => ({ ...v, name: hint.name, args: '' }))
  })
  let menuSel = $derived(Math.min(menuIndex, Math.max(0, menu.length - 1)))

  // choose: Tab writes the command (or value) out; Enter runs a value, or a command that needs no text
  function choose(c, run) {
    if (c.value) {
      if (run) send('/' + c.name + ' ' + c.value)
      else input = '/' + c.name + ' ' + c.value
    } else if (run && !c.args.startsWith('<')) send('/' + c.name)
    else input = '/' + c.name + ' '
  }

  async function remove() {
    if (!confirm(t('Delete this conversation for good? Its messages are gone; the activity log keeps what happened.'))) return
    try {
      await del('/sessions/' + id)
    } catch (e) {
      toast(e.message)
      return
    }
    go('chat')
    loadSessions()
  }

  // the model summarizes the conversation; the summary stands in for its messages from then on (they stay on screen)
  let compacting = $state(false)
  async function compact(focus = '', ask = true) {
    if (ask && !confirm(t('Compact this conversation? The model summarizes it, and from then on it gets the summary instead of the messages. You still see them here.'))) return
    const sid = id
    compacting = true
    try {
      await post('/sessions/' + sid + '/compact', { focus })
    } catch (e) {
      toast(e.message)
    }
    compacting = false
    if (id === sid) load(sid)
  }

  function keydown(e) {
    if (menu.length) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault()
        menuIndex = (menuSel + (e.key === 'ArrowDown' ? 1 : menu.length - 1)) % menu.length
        menuMoved = true
        return
      }
      // Enter after "/reasoning " with nothing picked runs the command itself (it shows the level), not the first value
      const valueUnpicked = menu[menuSel].value && !hint.typed.trim() && !menuMoved
      if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !valueUnpicked)) {
        e.preventDefault()
        choose(menu[menuSel], e.key === 'Enter')
        return
      }
      if (e.key === 'Escape') {
        menuClosed = true
        return
      }
    }
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !matchMedia('(max-width: 760px)').matches) {
      e.preventDefault()
      send()
    }
  }

  // grow the box with its text
  function autosize(el) {
    const fit = () => {
      el.style.height = 'auto'
      el.style.height = Math.min(el.scrollHeight, window.innerHeight * 0.4) + 'px'
    }
    el.addEventListener('input', fit)
    $effect(() => {
      input
      fit()
    })
  }

  // user and assistant messages; tool calls under the message that made them; numbers from the turn under the answer
  let rows = $derived.by(() => {
    if (!data) return []
    const byCall = new Map(data.tool_calls.map((c) => [c.turn_id + '/' + c.call_id, c]))
    const turns = new Map(data.turns.map((tr) => [tr.id, tr]))
    const callsPerTurn = new Map()
    for (const c of data.tool_calls) callsPerTurn.set(c.turn_id, (callsPerTurn.get(c.turn_id) || 0) + 1)
    const msgs = data.messages.filter((m) => m.role === 'user' || m.role === 'assistant')
    return msgs.map((m) => {
      const calls = (m.tool_calls || []).map((tc) => byCall.get(m.turn_id + '/' + tc.id)).filter(Boolean)
      const final = m.role === 'assistant' && !(m.tool_calls && m.tool_calls.length) && m.content
      let meta = null
      if (final && turns.has(m.turn_id)) {
        const tr = turns.get(m.turn_id)
        const secs = tr.finished_at ? (new Date(tr.finished_at) - new Date(tr.created_at)) / 1000 : null
        // generation speed: the tokens over the time spent generating them, not the whole turn (reading the
        // prompt, loading the model and tool calls are in secs); unknown for turns from before it was recorded
        meta = { model: tr.model.replace(/^.*\//, '').replace(/\.gguf$/, ''), tokens: tr.tokens_in + tr.tokens_out,
          secs, tools: callsPerTurn.get(tr.id) || 0, tps: tr.gen_ms > 0 ? tr.gen_tokens / (tr.gen_ms / 1000) : 0 }
      }
      return { ...m, calls, meta }
    })
  })

  // rows with a divider where the conversation was compacted: the messages before it reach the model only as a summary
  let shown = $derived.by(() => {
    if (!data?.session.summary) return rows
    const mark = { id: 'compacted', role: 'compacted', content: data.session.summary }
    const i = rows.findIndex((m) => m.id >= data.session.summary_before)
    return i < 0 ? [...rows, mark] : [...rows.slice(0, i), mark, ...rows.slice(i)]
  })

  let totals = $derived.by(() => {
    if (!data) return null
    let tokens = 0
    for (const tr of data.turns) tokens += tr.tokens_in + tr.tokens_out
    return { turns: data.turns.length, tokens, tools: data.tool_calls.length,
      denied: data.tool_calls.filter((c) => c.decision === 'deny').length }
  })

  let busy = $derived(live && live.status !== 'waiting')
  let current = $derived(app.models.active || '')
  let currentModel = $derived(app.models.models.find((m) => m.id === (current || app.models.default)) || {})
  let currentLoaded = $derived(currentModel.loaded)
  let currentSees = $derived(app.models.switchable ? !!currentModel.vision : !!app.models.default_vision)
  // the context the last model call used, of what the current model gets (0: the server does not say)
  let contextLimit = $derived((app.models.switchable ? currentModel.context_length : app.models.default_context_length) || 0)
  let contextUsed = $derived(data?.session.context_tokens || 0)
  let contextPct = $derived(contextLimit ? Math.min(100, Math.round((contextUsed / contextLimit) * 100)) : 0)
  const ktok = (n) => (n >= 1000 ? (n / 1000).toFixed(n >= 100000 ? 0 : 1).replace(/\.0$/, '') + 'k' : String(n))
  // the levels the current model takes (its own names, least to most) and what auto becomes for it
  let reasoningLevels = $derived((app.models.switchable ? currentModel.reasoning_levels : app.models.default_reasoning_levels) || [])
  let reasoningAuto = $derived((app.models.switchable ? currentModel.reasoning_auto : app.models.default_reasoning_auto) || '')
  let reasoning = $derived(nearestLevel(data ? data.session.reasoning || '' : draftReasoning, reasoningLevels))

  // as core's llm.NearestReasoning: a level the model does not take shows as the nearest one it does (off = none)
  function nearestLevel(want, levels) {
    if (!want || !levels.length || levels.includes(want)) return want
    const rank = (l) => (l === 'off' ? 0 : (app.models.reasoning_levels || []).indexOf(l))
    return levels.reduce((best, l) => {
      const d = Math.abs(rank(l) - rank(want)), bd = Math.abs(rank(best) - rank(want))
      return d < bd || (d === bd && rank(l) < rank(best)) ? l : best
    })
  }
  let blindImages = $derived(!currentSees && pending.some((p) => p.file?.kind === 'image'))

  $effect(() => {
    load(id)
    notes = []
    const cur = id
    untrack(() => voiceMode.on && voiceMode.session !== cur && stopLive()) // live mode belongs to one conversation
    return () => {
      if (stop) stop()
      stop = null
      live = null
    }
  })

  // leaving the chat ends live mode (microphone and camera off)
  $effect(() => () => untrack(() => voiceMode.on && stopLive()))

  $effect(() => {
    return onOwnerEvent((type) => {
      if (type.startsWith('approval') && id) reloadSoon()
    })
  })

  // speakers come and go (a machine starts, a connection drops), so the list is fetched now and then
  $effect(() => {
    if (!canSpeak) return
    refreshSpeakers()
    const iv = setInterval(refreshSpeakers, 15000)
    return () => clearInterval(iv)
  })

  const statusText = {
    running: t('Working'),
    thinking: t('Thinking'),
    starting: t('Waiting for the model'),
    waiting: t('Waiting for your approval'),
    compacting: t('Compacting the conversation: the model summarizes it'),
  }
  const suggestions = [t('What is the weather at home tomorrow?'), t('Which pods are not healthy?'), t('Remind me in an hour to stretch'), t('Find recent arXiv papers on retrieval')]
</script>

<div class="chat">
  <section class="conversation">
    <header class="conv-head">
      <!-- phones: opens the sidebar drawer (menu and conversations) -->
      <button class="ghost icon-btn menu-btn" onclick={() => (layout.drawer = true)} aria-label={t('Menu')}>
        <Icon name="menu" />{#if app.approvals}<span class="menu-dot"></span>{/if}
      </button>
      <div class="conv-title">
        <h3>{data ? data.session.title || t('New conversation') : t('New conversation')}</h3>
        {#if totals}
          <div class="conv-stats mono-sm">
            <span><b class="num">{totals.turns}</b> {t('turns')}</span>
            <span><b class="num">{num(totals.tokens)}</b> {t('tokens')}</span>
            <span><b class="num">{totals.tools}</b> {t('tool calls')}</span>
            {#if totals.denied}<span><b class="num">{totals.denied}</b> {t('denied')}</span>{/if}
            {#if contextUsed}
              <span class="ctx" title={contextLimit
                ? t('Context: the last model call used {u} of the {l} tokens this model gets ({p}%). At {a}% the conversation is compacted.', { u: num(contextUsed), l: num(contextLimit), p: contextPct, a: app.models.auto_compact || '-' })
                : t('Context: the last model call used {u} tokens. The model server does not say its limit.', { u: num(contextUsed) })}>
                <b class="num">{ktok(contextUsed)}</b>{#if contextLimit}<span class="num"> / {ktok(contextLimit)}</span>
                  <span class="ctx-bar"><span style:width={contextPct + '%'} class:warn={contextPct >= 75}></span></span>{/if}
                {t('context')}
              </span>
            {/if}
            {#if data?.session.tainted}<span class="tag warn" title={t('This conversation has read text from outside (web pages, documents). Actions and messages now always ask you first, because that text could try to steer Athena.')}>{t('outside text')}</span>{/if}
          </div>
        {/if}
      </div>
      {#if data}
        <button class="ghost icon-btn" onclick={() => compact()} disabled={compacting || !!live || !data.messages.length}
          title={compacting ? t('Compacting...') : t('Compact: the model summarizes the conversation, so it takes less context')}
          aria-label={t('Compact')}><Icon name={compacting ? 'jobs' : 'collapse'} size={16} /></button>
        <button class="ghost icon-btn" onclick={rename} title={t('Rename')} aria-label={t('Rename')}><Icon name="edit" size={16} /></button>
        <button class="ghost icon-btn" onclick={remove} title={t('Delete')} aria-label={t('Delete')}><Icon name="trash" size={16} /></button>
      {/if}
    </header>

    <div class="messages" bind:this={scroller}>
      {#if !data && !live}
        <div class="empty">
          <div class="label">{t('Athena')}</div>
          <h1>{t('What can I do for you?')}</h1>
          <p class="muted">{t('Ask, look things up, plan. Anything that changes something asks you first.')}</p>
          <div class="suggestions">
            {#each suggestions as s}<button class="pill" onclick={() => send(s)}>{s}</button>{/each}
          </div>
          {#if app.stats && app.status}
            <div class="kpis">
              <Kpi label={t('Today')} value={num(app.stats.turns_24h)} note={t('turns')} />
              <Kpi label={t('Tools')} value={app.status.servers.reduce((n, s) => n + s.tools, 0)} note={t('{n} servers up', { n: app.status.servers.filter((s) => s.up).length })} />
              <Kpi label={t('Waiting')} value={app.stats.approvals_waiting} note={t('approvals')} tone={app.stats.approvals_waiting ? 'warn' : ''} href="#/approvals" />
            </div>
          {/if}
        </div>
      {/if}
      {#each shown as m (m.id)}
        {#if m.role === 'compacted'}
          <details class="compacted">
            <summary class="mono-sm">{t('Compacted: the model gets this summary instead of the messages above')}</summary>
            <div class="bubble"><Answer text={m.content} /></div>
          </details>
        {:else}
        <div class="msg {m.role}">
          {#if m.role === 'user'}
            {#if m.files?.length}<Attachments files={m.files} />{/if}
            {#if m.content}<div class="bubble">{m.content}</div>{/if}
          {:else}
            {#each m.calls as c (c.id)}<ToolCall call={c} />{/each}
            {#if m.content}<div class="bubble"><Answer text={m.content} /></div>{/if}
            {#if m.meta}
              <div class="msg-meta mono-sm">
                {#if canSpeak}
                  <button class="ghost icon-btn speak-btn" class:on={player.id === m.id} onclick={() => (player.id === m.id ? stopSpeech() : speak(m.id))}
                    title={player.id === m.id ? t('Stop reading') : t('Read aloud')} aria-label={player.id === m.id ? t('Stop reading') : t('Read aloud')}>
                    <Icon name={player.id === m.id && !player.loading ? 'stop' : 'speaker'} size={14} />
                  </button>
                {/if}
                {#if m.meta.model}<span>{m.meta.model}</span>{/if}
                <span class="num">{num(m.meta.tokens)} tok</span>
                {#if m.meta.secs != null}<span class="num" title={t('The whole answer, from sending to done')}>{dur(m.meta.secs)}</span>{/if}
                {#if m.meta.tps > 0}<span class="num" title={t('Generation speed: tokens per second while the model writes, without reading the prompt or waiting')}>{m.meta.tps.toFixed(1)} tok/s</span>{/if}
                {#if m.meta.tools}<span class="num">{m.meta.tools} {m.meta.tools === 1 ? t('tool') : t('tools')}</span>{/if}
              </div>
            {/if}
          {/if}
        </div>
        {/if}
      {/each}
      {#if data?.approvals.length}
        <div class="waiting">
          <div class="label">{t('Waiting for your answer')}</div>
          {#each data.approvals as a (a.id)}
            <ApprovalCard approval={a} onanswered={() => load(id)} />
          {/each}
        </div>
      {/if}
      {#if live}
        <div class="msg assistant">
          {#if live.recalled.length}
            <div class="mono-sm" title={live.recalled.map((r) => r.text).join('\n')}>{t('Recalled {n} memories', { n: live.recalled.length })}</div>
          {/if}
          {#if live.text}<div class="bubble"><Answer text={live.text} /></div>{/if}
          {#if live.status !== 'waiting' || !data?.approvals.length}
            <div class="status-line mono-sm">
              {#if live.status !== 'waiting'}<span class="pulse"></span>{/if}
              <span>{statusText[live.status] || live.status}</span>
              {#if live.round}<span class="num">{t('round')} {live.round}</span>{/if}
              {#if live.model}<span>{live.model}</span>{/if}
              {#if live.detail}<span>{live.detail}</span>{/if}
            </div>
          {/if}
        </div>
      {/if}
      {#each notes as n (n.id)}
        <div class="cmd-note">
          <div class="cmd-note-head mono-sm">
            <span>{n.title}</span>
            <button class="ghost icon-btn" onclick={() => (notes = notes.filter((x) => x.id !== n.id))} aria-label={t('Close')}><Icon name="close" size={14} /></button>
          </div>
          <Answer text={n.body} />
        </div>
      {/each}
    </div>

    <div class="composer-wrap">
      {#if voiceMode.on}
        <LivePanel />
      {:else}
      <form class="composer" class:dragging onsubmit={(e) => { e.preventDefault(); send() }}
        ondragover={(e) => { e.preventDefault(); dragging = true }} ondragleave={() => (dragging = false)} ondrop={drop}>
        {#if pending.length}
          <div class="pending">
            {#each pending as p (p.key)}
              <div class="file-chip" class:bad={p.error} title={p.error || p.file?.note || ''}>
                <Icon name={p.file?.kind === 'image' ? 'image' : 'file'} size={15} />
                <span class="fc-name">{p.name}</span>
                {#if p.error}
                  <span class="mono-sm">{t('failed')}</span>
                {:else if !p.file}
                  <span class="mono-sm num">{Math.round(p.progress * 100)}%</span>
                {:else}
                  <span class="mono-sm">{bytes(p.size)}{p.file.pages ? ' / ' + t('{n} pages', { n: p.file.pages }) : ''}</span>
                  {#if p.file.kind === 'binary' || (p.file.kind !== 'image' && !p.file.chars)}<span class="tag">{t('not read')}</span>{:else if p.file.note}<span class="tag warn">{t('partly read')}</span>{/if}
                {/if}
                <button type="button" class="ghost icon-btn" onclick={() => removeFile(p.key)} aria-label={t('Remove {f}', { f: p.name })}><Icon name="close" size={14} /></button>
              </div>
            {/each}
          </div>
          {#if blindImages}
            <div class="mono-sm warn-note">{t('The current model cannot see images: it only gets their names. Pick a model that sees images to ask about them.')}</div>
          {/if}
          <div class="mono-sm muted">{t('Attached files count as outside text: actions and messages in this conversation will ask you first.')}</div>
        {/if}
        {#if menu.length}
          <ul class="cmd-menu" role="listbox" aria-label={t('Commands')}>
            {#each menu as c, i (c.value ?? c.name)}
              <li role="option" aria-selected={i === menuSel}>
                <button type="button" class:active={i === menuSel} onmousedown={(e) => e.preventDefault()} onclick={() => choose(c, !!c.value)}>
                  {#if c.value}
                    <span class="cmd-name">/{c.name}<span class="cmd-value">{c.value}</span></span>
                  {:else}
                    <span class="cmd-name">/{c.name}{#if c.args}<span class="muted">{c.args}</span>{/if}</span>
                  {/if}
                  <span class="cmd-desc">{c.desc}</span>
                  {#if !c.builtin && !c.value}<span class="tag">{t('yours')}</span>{/if}
                </button>
              </li>
            {/each}
          </ul>
        {:else if hint}
          <div class="cmd-hint" aria-live="polite">
            <span class="cmd-name">/{hint.name}{#if hint.args}<span class="muted">{hint.args}</span>{/if}</span>
            <span class="cmd-desc">{hint.desc}</span>
          </div>
        {/if}
        <textarea bind:value={input} use:autosize onkeydown={keydown} onpaste={paste} rows="1" placeholder={t('Message Athena, or / for commands')} aria-label={t('Message')} disabled={sending}
          oninput={() => { menuIndex = 0; menuMoved = false; if (!input.startsWith('/')) menuClosed = false }}></textarea>
        <div class="composer-bar">
          <input type="file" multiple bind:this={picker} class="file-input" onchange={(e) => { addFiles(e.currentTarget.files); e.currentTarget.value = '' }} />
          <button type="button" class="ghost icon-btn" onclick={() => picker.click()} title={t('Attach files: images, documents, code (up to {n} MB each)', { n: MAX_MB })} aria-label={t('Attach files')}><Icon name="attach" size={17} /></button>
          {#if app.models.switchable && app.models.models.length}
            <label class="model-pick" title={t('The one model Athena uses, in every conversation and job. Only one model runs at a time; switching loads the new one on the next answer.')}>
              <span class="dot" class:ok={currentLoaded}></span>
              <select value={current} disabled={switching} onchange={(e) => pickModel(e.currentTarget.value)} aria-label={t('Model for all of Athena')}>
                <option value="">{app.models.default} ({t('default')})</option>
                {#each app.models.models.filter((m) => m.id !== app.models.default) as m (m.id)}
                  <option value={m.id}>{m.id}{m.loaded ? ' (' + t('loaded') + ')' : ''}{m.vision ? ', ' + t('sees images') : ''}{m.endpoint !== 'primary' ? ', ' + m.endpoint : ''}</option>
                {/each}
              </select>
            </label>
          {:else if app.models.default}
            <span class="mono-sm">{app.models.default}</span>
          {/if}
          {#if reasoningLevels.length}
            <select class="reasoning-pick" value={reasoning} onchange={(e) => pickReasoning(e.currentTarget.value)}
              title={t('How long the model thinks before it answers, in this conversation. More thinking is slower but can be better on hard questions.')}
              aria-label={t('Reasoning effort')}>
              <option value="">{t('Reasoning: auto ({l})', { l: reasoningAuto || t('model default') })}</option>
              {#each reasoningLevels as l (l)}<option value={l}>{t('Reasoning: {l}', { l })}</option>{/each}
            </select>
          {/if}
          {#if canSpeak}
            <button type="button" class="ghost icon-btn read-aloud" class:on={player.auto} onclick={toggleAuto} aria-pressed={player.auto}
              title={player.auto ? t('Reading new answers aloud. Press to stop.') : t('Read new answers aloud')}
              aria-label={t('Read answers aloud')}><Icon name="speaker" size={17} /></button>
            {#if player.speakers.length || player.target}
              <select class="speaker-pick" value={player.target} onchange={(e) => setTarget(e.currentTarget.value)}
                title={t('Where answers are read aloud')} aria-label={t('Play on')}>
                <option value="">{t('This device')}</option>
                {#each player.speakers as s (s.name)}<option value={s.name}>{s.name}</option>{/each}
                {#if player.target && !player.speakers.some((s) => s.name === player.target)}
                  <option value={player.target} disabled>{player.target} ({t('offline')})</option>
                {/if}
              </select>
              {#each player.speakers.filter((s) => s.name === player.target) as s (s.name)}<VolumeControl speaker={s} compact />{/each}
            {/if}
            <button type="button" class="ghost icon-btn" onclick={goLive} disabled={voiceMode.starting || sending}
              title={window.isSecureContext ? t('Live mode: talk with Athena out loud, with the camera') : t('Live mode needs Athena on an https:// address')}
              aria-label={t('Live mode')}><Icon name="live" size={17} /></button>
          {/if}
          <span class="mono-sm hide-narrow">{t('Enter to send, Shift+Enter for a new line')}</span>
          {#if live}
            <button type="button" class="icon-btn send" onclick={cancel} title={t('Stop')} aria-label={t('Stop')}><Icon name="stop" size={16} /></button>
          {:else}
            <button type="submit" class="primary icon-btn send" disabled={(!input.trim() && !ready.length) || sending || busy || uploading} aria-label={t('Send')}><Icon name="send" size={17} /></button>
          {/if}
        </div>
      </form>
      {/if}
    </div>
  </section>
</div>
