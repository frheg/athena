<script>
  // The user's own slash commands: /name in the chat sends the prompt, with $ARGS replaced by what follows the name.
  import { put } from '../../lib/api.js'
  import { t } from '../../lib/i18n.js'
  import { app, toast, refreshCommands } from '../../lib/state.svelte.js'
  import { builtins } from '../../lib/commands.js'
  import Icon from '../../lib/Icon.svelte'

  let form = $state(null) // the command being written: { name, description, prompt, old }
  const blank = { name: '', description: '', prompt: '', old: '' }

  async function save(list) {
    try {
      await put('/commands', { commands: list })
      await refreshCommands()
      return true
    } catch (e) {
      toast(e.message)
      return false
    }
  }

  async function submit() {
    const name = form.name.trim().replace(/^\//, '').toLowerCase()
    if (builtins.some((b) => b.name === name || (b.aliases || []).includes(name))) {
      toast(t('/{n} is a built-in command; pick another name.', { n: name }))
      return
    }
    const rest = app.commands.filter((c) => c.name !== form.old)
    const c = { name, description: form.description, prompt: form.prompt }
    if (await save([...rest, c].sort((a, b) => a.name.localeCompare(b.name)))) form = null
  }

  async function remove(c) {
    if (!confirm(t('Delete /{n}?', { n: c.name }))) return
    await save(app.commands.filter((x) => x.name !== c.name))
  }
</script>

<h2>{t('Your commands')}</h2>
<p class="muted small">{t('Type /name in the chat to send the prompt. $ARGS in the prompt becomes the text after the name; without $ARGS that text goes at the end. Type / to see every command.')}</p>
<div class="card">
  <ul class="list">
    {#each app.commands as c (c.name)}
      <li>
        <code class="tool-name">/{c.name}</code>
        <span class="grow small">{c.description || c.prompt}</span>
        <button class="ghost" onclick={() => (form = { ...c, old: c.name })}><Icon name="edit" size={14} />{t('Edit')}</button>
        <button class="danger" onclick={() => remove(c)}>{t('Delete')}</button>
      </li>
    {:else}
      <li class="empty-note">{t('None yet.')}</li>
    {/each}
  </ul>
  {#if form}
    <form class="cmd-form" onsubmit={(e) => { e.preventDefault(); submit() }}>
      <label class="field"><span class="label">{t('Name')}</span>
        <input bind:value={form.name} required placeholder="summarize" /></label>
      <label class="field"><span class="label">{t('Description (shown in the list)')}</span>
        <input bind:value={form.description} maxlength="200" placeholder={t('Summary as five bullet points')} /></label>
      <label class="field"><span class="label">{t('Prompt')}</span>
        <textarea bind:value={form.prompt} rows="4" required placeholder={t('Summarize this as five bullet points, most important first: $ARGS')}></textarea></label>
      <div class="row">
        <button class="primary" type="submit">{t('Save')}</button>
        <button type="button" class="ghost" onclick={() => (form = null)}>{t('Cancel')}</button>
      </div>
    </form>
  {:else}
    <button class="primary" style:margin-top="0.8rem" onclick={() => (form = { ...blank })}><Icon name="plus" size={15} />{t('New command')}</button>
  {/if}
</div>
