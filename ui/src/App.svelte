<script>
  import { onMount } from 'svelte'
  import { app, layout, go, startOwnerStream, refreshSessions, toggleSidebar, toast } from './lib/state.svelte.js'
  import { del } from './lib/api.js'
  import { t } from './lib/i18n.js'
  import { num, when } from './lib/format.js'
  import Icon from './lib/Icon.svelte'
  import Chat from './views/Chat.svelte'
  import Overview from './views/Overview.svelte'
  import Approvals from './views/Approvals.svelte'
  import Memory from './views/Memory.svelte'
  import Activity from './views/Activity.svelte'
  import Jobs from './views/Jobs.svelte'
  import Settings from './views/Settings.svelte'

  const views = [
    { id: 'chat', label: t('Chat'), icon: 'chat' },
    { id: 'overview', label: t('Overview'), icon: 'overview' },
    { id: 'approvals', label: t('Approvals'), icon: 'approvals' },
    { id: 'memory', label: t('Memory'), icon: 'memory' },
    { id: 'jobs', label: t('Jobs'), icon: 'jobs' },
    { id: 'activity', label: t('Activity'), icon: 'activity' },
    { id: 'settings', label: t('Settings'), icon: 'settings' },
  ]

  onMount(() => startOwnerStream())

  function badge(id) {
    if (id === 'approvals') return app.approvals
    if (id === 'jobs') return app.unread
    return 0
  }

  function newChat() {
    go('chat')
    layout.drawer = false
  }

  async function removeSession(s) {
    const name = s.title || t('New conversation')
    if (!confirm(t('Delete "{c}" for good? Its messages are gone; the activity log keeps what happened.', { c: name }))) return
    try {
      await del('/sessions/' + s.id)
    } catch (e) {
      toast(e.message)
      return
    }
    if (app.route.view === 'chat' && app.route.id === s.id) go('chat')
    refreshSessions()
  }

  let serversUp = $derived(app.status ? app.status.servers.filter((s) => s.up).length : 0)
  let serversAll = $derived(app.status ? app.status.servers.length : 0)
  let waiting = $derived(views.reduce((n, v) => n + badge(v.id), 0))
  let current = $derived(views.find((v) => v.id === app.route.view)?.label || '')
</script>

<!-- one sidebar, as in Claude: the menu, then the conversations. Folded to icons on wide screens, a drawer on phones -->
<div class="shell" class:folded={!layout.sidebar} class:drawer={layout.drawer}>
  <nav class="rail" aria-label={t('Main')}>
    <div class="rail-top">
      <a class="brand" href="#/chat">Athena</a>
      <button class="ghost icon-btn rail-fold" onclick={toggleSidebar} aria-pressed={!layout.sidebar}
        title={layout.sidebar ? t('Fold the sidebar') : t('Open the sidebar')} aria-label={t('Sidebar')}><Icon name="sidebar" /></button>
      <button class="ghost icon-btn rail-close" onclick={() => (layout.drawer = false)} aria-label={t('Close')}><Icon name="close" /></button>
    </div>
    <button class="primary rail-new" onclick={newChat} title={t('New conversation')}><Icon name="plus" size={15} /><span>{t('New chat')}</span></button>
    <div class="rail-links">
      {#each views as v}
        <a href={'#/' + v.id} class:active={app.route.view === v.id && !(v.id === 'chat' && app.route.id)} title={v.label}>
          <Icon name={v.icon} />
          <span>{v.label}</span>
          {#if badge(v.id) > 0}<span class="count">{badge(v.id)}</span>{/if}
        </a>
      {/each}
    </div>
    <div class="recents">
      <div class="label recents-head">{t('Conversations')} <span class="num">{app.sessions.length}</span></div>
      <div class="search">
        <Icon name="search" size={15} />
        <input type="search" placeholder={t('Search conversations')} bind:value={app.sessionQuery} oninput={refreshSessions}
          aria-label={t('Search conversations')} />
      </div>
      <ul>
        {#each app.sessions as s (s.id)}
          <li>
            <a href={'#/chat/' + s.id} class:active={app.route.view === 'chat' && s.id === app.route.id}>
              <span class="s-title">{s.title || t('New conversation')}</span>
              <span class="s-meta">
                <span class="mono-sm">{when(s.updated_at)}</span>
                {#if s.principal !== 'user'}<span class="tag">{t('job')}</span>{/if}
                {#if s.tainted}<span class="tag warn" title={t('Has read outside text')}>{t('ext')}</span>{/if}
              </span>
            </a>
            <button class="ghost icon-btn s-del" onclick={() => removeSession(s)} title={t('Delete')}
              aria-label={t('Delete {c}', { c: s.title || t('New conversation') })}><Icon name="trash" size={14} /></button>
          </li>
        {:else}
          <li class="empty-note">{app.sessionQuery ? t('No match.') : t('No conversations yet.')}</li>
        {/each}
      </ul>
    </div>
    <div class="rail-foot">
      <div class="foot-row"><span class="dot" class:ok={app.online} class:bad={!app.online}></span>{app.online ? t('Online') : t('Offline')}
        {#if app.status}<span class="mono-sm">{t('Tools')} <b class="num">{serversUp}/{serversAll}</b></span>{/if}
        {#if app.stats}<span class="mono-sm">{t('Today')} <b class="num">{num(app.stats.turns_24h)}</b></span>{/if}
      </div>
      {#if app.status}
        <div class="foot-row mono-sm" title={t('The model Athena uses now')}>{app.models.active || app.models.default || app.status.info.model}</div>
      {/if}
    </div>
  </nav>
  {#if layout.drawer}<button class="drawer-backdrop" aria-label={t('Close')} onclick={() => (layout.drawer = false)}></button>{/if}

  <main class="main">
    {#if app.route.view !== 'chat'}
      <!-- phones only: the chat has this button in its own header -->
      <div class="phonebar">
        <button class="ghost icon-btn menu-btn" onclick={() => (layout.drawer = true)} aria-label={t('Menu')}>
          <Icon name="menu" />{#if waiting}<span class="menu-dot"></span>{/if}
        </button>
        <span class="phonebar-title">{current}</span>
      </div>
    {/if}
    {#if app.route.view === 'chat'}
      <Chat id={app.route.id} />
    {:else if app.route.view === 'overview' || app.route.view === 'status'}
      <Overview />
    {:else if app.route.view === 'approvals'}
      <Approvals />
    {:else if app.route.view === 'memory'}
      <Memory />
    {:else if app.route.view === 'jobs'}
      <Jobs />
    {:else if app.route.view === 'activity'}
      <Activity />
    {:else if app.route.view === 'settings'}
      <Settings />
    {:else}
      <div class="page"><p class="muted">{t('Nothing here.')} <a href="#/chat">{t('Back to chat')}</a></p></div>
    {/if}
  </main>

  {#if app.toast}<div class="toast" role="status">{app.toast}</div>{/if}
</div>
