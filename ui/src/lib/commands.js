// Slash commands: typed at the start of a message in the chat. The chat runs the built-in ones (Chat.svelte); the
// user's own (Settings) send their prompt, with $ARGS replaced by what follows the name.
import { t } from './i18n.js'

// name, other names, what may follow, what it does, whether it needs an open conversation
export const builtins = [
  { name: 'help', args: '', desc: t('List the commands') },
  { name: 'new', aliases: ['clear'], args: '', desc: t('Start a new conversation') },
  { name: 'compact', args: t('[what to keep]'), desc: t('Summarize the conversation so it takes less context'), chat: true },
  { name: 'context', args: '', desc: t('How much context the conversation uses, and its summary'), chat: true },
  { name: 'usage', args: '', desc: t('Tokens, time, tool calls and speed in this conversation'), chat: true },
  { name: 'retry', args: '', desc: t('Answer the last message again'), chat: true },
  { name: 'stop', args: '', desc: t('Stop the running answer'), chat: true },
  { name: 'rename', args: t('<title>'), desc: t('Rename the conversation'), chat: true },
  { name: 'export', args: '', desc: t('Download the conversation as Markdown'), chat: true },
  { name: 'delete', args: '', desc: t('Delete the conversation for good'), chat: true },
  { name: 'model', args: t('[name]'), desc: t('List the models, or switch to one (for all of Athena)') },
  { name: 'reasoning', aliases: ['think'], args: t('[level]'), desc: t('Show or set how long the model thinks, in this conversation') },
  { name: 'remember', args: t('<text>'), desc: t('Store a memory as you write it') },
  { name: 'memory', args: t('[search]'), desc: t('Open Memory, searching for the text') },
  { name: 'remind', args: t('<when> <what>'), desc: t('Set a reminder') },
  { name: 'job', args: t('[prompt]'), desc: t('Make a scheduled job with this prompt') },
  { name: 'live', args: '', desc: t('Start live mode: talk out loud, with the camera') },
  { name: 'speak', args: '', desc: t('Read new answers aloud, or stop') },
  { name: 'status', args: '', desc: t('Tool servers, the model and memory: what is up') },
]

// parse splits "/name rest" into the name (lowercase) and the rest; null when the text is not a command's shape
export function parse(text) {
  const m = /^\/([a-zA-Z][\w-]*)(?:\s+([\s\S]*))?$/.exec(text.trim())
  return m ? { name: m[1].toLowerCase(), args: (m[2] || '').trim() } : null
}

// find returns the command named name: a built-in (by name or other name) or one of the user's, else null
export function find(name, custom) {
  const b = builtins.find((c) => c.name === name || (c.aliases || []).includes(name))
  if (b) return { ...b, builtin: true }
  const c = custom.find((c) => c.name === name)
  return c ? { name: c.name, args: c.prompt.includes('$ARGS') ? t('[text]') : '', desc: c.description || c.prompt, prompt: c.prompt } : null
}

// suggest lists the commands whose name (or other name) starts with what is typed after the slash
export function suggest(typed, custom) {
  const all = [...builtins.map((c) => ({ ...c, builtin: true })),
    ...custom.filter((c) => !builtins.some((b) => b.name === c.name)).map((c) => find(c.name, custom))]
  const p = typed.toLowerCase()
  return all.filter((c) => c.name.startsWith(p) || (c.aliases || []).some((a) => a.startsWith(p)))
}

// expand fills a user's command in: $ARGS is what followed the name; without $ARGS, that text goes at the end
export function expand(prompt, args) {
  if (prompt.includes('$ARGS')) return prompt.replaceAll('$ARGS', args)
  return args ? prompt + '\n\n' + args : prompt
}

// markdown writes a conversation as Markdown: the messages, with each tool call as a line
export function markdown(data) {
  const out = ['# ' + (data.session.title || t('Conversation')), '']
  const calls = new Map(data.tool_calls.map((c) => [c.turn_id + '/' + c.call_id, c]))
  for (const m of data.messages) {
    if (m.role === 'user') {
      out.push('## ' + t('You') + ' (' + new Date(m.created_at).toLocaleString() + ')', '', m.content || '')
      for (const f of m.files || []) out.push('', '- ' + t('Attached: {f}', { f: f.name }))
      out.push('')
    } else if (m.role === 'assistant') {
      for (const tc of m.tool_calls || []) {
        const c = calls.get(m.turn_id + '/' + tc.id)
        out.push('> ' + t('Tool') + ': `' + (c ? c.tool : tc.function?.name) + '`' + (c ? ' (' + c.status + ')' : ''), '')
      }
      if (m.content) out.push('## Athena', '', m.content, '')
    }
  }
  return out.join('\n')
}
