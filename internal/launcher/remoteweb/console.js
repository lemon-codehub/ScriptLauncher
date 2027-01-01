const $ = (id) => document.getElementById(id)

const statusNames = {
  running: '运行中',
  success: '执行成功',
  failed: '执行失败',
  stopped: '已停止',
}

const themeOrder = ['system', 'light', 'dark']
const themeLabels = { system: '跟随系统', light: '浅色', dark: '深色' }
const themePaths = {
  system: '<rect width="20" height="14" x="2" y="3" rx="2"/><line x1="8" x2="16" y1="21" y2="21"/><line x1="12" x2="12" y1="17" y2="21"/>',
  light: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>',
  dark: '<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>',
}

const uiPaths = {
  play: '<polygon points="6 3 20 12 6 21 6 3" fill="currentColor" stroke="none"/>',
  stop: '<rect width="12" height="12" x="6" y="6" rx="2" fill="currentColor" stroke="none"/>',
  terminal: '<polyline points="4 17 10 11 4 5"/><line x1="12" x2="20" y1="19" y2="19"/>',
  layers: '<path d="M12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83z"/><path d="M2 12a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 12"/><path d="M2 17a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 17"/>',
  copy: '<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
}

const deviceKey = 'script-launcher-device'
const codeKey = 'script-launcher-access-code'
const themeKey = 'script-launcher-theme'
const desktopMQ = window.matchMedia('(min-width: 860px)')
const svgParser = new DOMParser()

let authorization = ''
let tasks = []
let selectedRun = null
let activeGroupId = 0
let sortMode = 'group' // 'group' | 'frequency'
let searchQuery = ''
let logState = 'closed' // 'closed' | 'open' | 'tall'
let currentTheme = 'system'
let logRequest
let listRequest
let listTimer
let copyTimer
let listOffline = false
const pending = new Set()
const stoppingRuns = new Set()
const iconCache = new Map() // key -> { url?: string, promise?: Promise<string | null> }

function message(id, text = '') {
  const node = $(id)
  node.textContent = text
  node.hidden = !text
}

function storedCode(value) {
  try {
    if (value === undefined) return sessionStorage.getItem(codeKey) || ''
    if (value) sessionStorage.setItem(codeKey, value)
    else sessionStorage.removeItem(codeKey)
  } catch {
    return ''
  }
}

function deviceAuth() {
  try {
    const nonce = localStorage.getItem(deviceKey)
    if (nonce) return 'Device ' + nonce
  } catch {}
  return ''
}

function forgetDevice(auth) {
  if (!auth || deviceAuth() !== auth) return
  try { localStorage.removeItem(deviceKey) } catch {}
}

async function rememberDevice(duration) {
  const current = authorization
  if (!current.startsWith('Bearer ')) return
  $('save-device').disabled = true
  $('device-duration').disabled = true
  try {
    const { nonce } = await request('/api/session?duration=' + encodeURIComponent(duration), { method: 'POST' })
    if (current !== authorization) return
    // Check that this browser actually accepts the HttpOnly cookie.
    const device = 'Device ' + nonce
    const check = await fetch('/api/session', { method: 'HEAD', cache: 'no-store', headers: { Authorization: device } })
    if (current !== authorization) return
    if (!check.ok) throw new Error()
    localStorage.setItem(deviceKey, nonce)
    storedCode('')
    authorization = device
    $('device-prompt').hidden = true
  } catch {
    if (current !== authorization) return
    $('device-message').textContent = '未记住设备，请检查 Cookie 和网站存储权限。'
    $('device-prompt').hidden = false
  } finally {
    $('save-device').disabled = false
    $('device-duration').disabled = false
  }
}

function logout() {
  const device = deviceAuth()
  if (device) {
    fetch('/api/session', { method: 'DELETE', headers: { Authorization: device }, keepalive: true }).catch(() => {})
    forgetDevice(device)
  }
  storedCode('')
  disconnect()
}

function storedTheme(value) {
  try {
    if (value === undefined) return localStorage.getItem(themeKey) || 'system'
    localStorage.setItem(themeKey, value)
  } catch {
    return 'system'
  }
}

function createSvg(innerMarkup) {
  const markup = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${innerMarkup || uiPaths.terminal}</svg>`
  const doc = svgParser.parseFromString(markup, 'image/svg+xml')
  const svg = doc.documentElement
  if (svg && svg.nodeName === 'svg' && !doc.querySelector('parsererror')) {
    return document.importNode(svg, true)
  }
  const fallback = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
  fallback.setAttribute('viewBox', '0 0 24 24')
  fallback.setAttribute('aria-hidden', 'true')
  return fallback
}

function clearIconCache() {
  for (const entry of iconCache.values()) {
    if (entry.url) URL.revokeObjectURL(entry.url)
  }
  iconCache.clear()
}

function loadCustomIconUrl(endpoint, hash) {
  const key = `${endpoint}:${hash}`
  const existing = iconCache.get(key)
  if (existing?.url) return Promise.resolve(existing.url)
  if (existing?.promise) return existing.promise
  const code = authorization
  const promise = fetch(endpoint, {
    cache: 'no-store',
    headers: { Authorization: code },
  })
    .then((res) => (res.ok ? res.blob() : null))
    .then((blob) => {
      if (!blob || authorization !== code) {
        iconCache.delete(key)
        return null
      }
      const url = URL.createObjectURL(blob)
      iconCache.set(key, { url })
      return url
    })
    .catch(() => {
      iconCache.delete(key)
      return null
    })
  iconCache.set(key, { promise })
  return promise
}

function renderIconInto(container, icon, imageEndpoint) {
  container.replaceChildren()
  if (icon?.kind === 'emoji' && icon.value) {
    const span = document.createElement('span')
    span.className = 'emoji-glyph'
    span.textContent = icon.value
    container.append(span)
    return
  }
  if (icon?.kind === 'image' && icon.hash && imageEndpoint) {
    const key = `${imageEndpoint}:${icon.hash}`
    const cached = iconCache.get(key)
    if (cached?.url) {
      const img = document.createElement('img')
      img.src = cached.url
      img.alt = ''
      container.append(img)
      return
    }
    container.append(createSvg(uiPaths.terminal))
    loadCustomIconUrl(imageEndpoint, icon.hash).then((url) => {
      if (!url || !container.isConnected) return
      const img = document.createElement('img')
      img.src = url
      img.alt = ''
      container.replaceChildren(img)
    })
    return
  }
  container.append(createSvg(icon?.value || uiPaths.terminal))
}

// Both media variants must reflect the in-app override, even if it differs
// from the OS. Match the overscroll area and the mobile log sheet's dimming.
function syncStatusBar() {
  const root = document.documentElement
  const styles = getComputedStyle(root)
  let color = styles.getPropertyValue($('login').hidden ? '--canvas' : '--rail').trim()
  if (document.body.classList.contains('sheet-open')) {
    const brightness = 1 - Number(styles.getPropertyValue('--scrim-opacity'))
    color = color.replace(/[a-f0-9]{2}/gi, (hex) =>
      Math.round(parseInt(hex, 16) * brightness).toString(16).padStart(2, '0'))
  }
  root.style.backgroundColor = color
  for (const meta of document.querySelectorAll('meta[name="theme-color"]')) {
    if (meta.content !== color) meta.content = color
  }
}

function applyTheme(theme) {
  currentTheme = themeOrder.includes(theme) ? theme : 'system'
  if (currentTheme === 'system') {
    document.documentElement.removeAttribute('data-theme')
  } else {
    document.documentElement.dataset.theme = currentTheme
  }
  syncStatusBar()
  storedTheme(currentTheme)
  const label = themeLabels[currentTheme]
  for (const btnId of ['theme-toggle-desktop', 'theme-toggle-mobile']) {
    const btn = $(btnId)
    if (!btn) continue
    btn.title = `外观：${label}（点击切换）`
    btn.setAttribute('aria-label', `外观：${label}，点击切换`)
    const iconSlot = btn.querySelector('.theme-icon')
    if (iconSlot) iconSlot.replaceChildren(createSvg(themePaths[currentTheme]))
    const labelSlot = btn.querySelector('.theme-label')
    if (labelSlot) labelSlot.textContent = label
  }
}

function cycleTheme() {
  const next = themeOrder[(themeOrder.indexOf(currentTheme) + 1) % themeOrder.length]
  applyTheme(next)
}

// Record visits and user input, never the five-second background poll itself.
let userActivity = true
for (const type of ['pointerdown', 'keydown', 'visibilitychange']) {
  document.addEventListener(type, () => {
    if (!document.hidden) userActivity = true
  }, { capture: true })
}

async function request(path, options = {}) {
  const code = authorization
  const headers = { Authorization: code }
  if (path === '/api/tasks' && code.startsWith('Device ') && userActivity && !document.hidden) {
    headers['X-Launcher-Active'] = '1'
  }
  const response = await fetch(path, { ...options, cache: 'no-store', headers })
  if (response.ok && headers['X-Launcher-Active']) userActivity = false
  if (response.status === 204) return
  const body = await response.json()
  if (!response.ok) {
    if (response.status === 401 && authorization && authorization === code) {
      forgetDevice(code)
      storedCode('')
      disconnect(body.error)
    }
    const error = new Error(body.error || '请求失败')
    error.status = response.status
    throw error
  }
  return body
}

function disconnect(reason = '') {
  clearTimeout(listTimer)
  clearTimeout(copyTimer)
  setCopyFeedback(false)
  listRequest?.abort()
  logRequest?.abort()
  clearIconCache()
  authorization = ''
  selectedRun = null
  tasks = []
  activeGroupId = 0
  searchQuery = ''
  pending.clear()
  stoppingRuns.clear()
  $('device-prompt').hidden = true
  $('retry').hidden = !(deviceAuth() || storedCode())
  durationPopup.close()
  setDuration($('remember'), 'long')
  setDuration($('device-duration'), 'long')
  $('access-code').value = ''
  setCodeVisibility(false)
  $('console').hidden = true
  $('login').hidden = false
  setLogState('closed')
  message('login-error', reason)
}

function setCodeVisibility(visible) {
  $('access-code').type = visible ? 'text' : 'password'
  $('toggle-code').textContent = visible ? '隐藏' : '显示'
  $('toggle-code').setAttribute('aria-pressed', String(visible))
}

function setConnection(online) {
  const text = online ? '已连接' : '连接中断'
  const desktopDot = $('connection-desktop')
  desktopDot.toggleAttribute('data-offline', !online)
  desktopDot.title = text
  desktopDot.setAttribute('aria-label', text)

  $('connection-mobile-dot').toggleAttribute('data-offline', !online)

  const mobilePill = $('connection-mobile')
  mobilePill.textContent = text
  mobilePill.toggleAttribute('data-offline', !online)
  mobilePill.hidden = online
}

function setLogState(next) {
  logState = next
  $('console').dataset.logState = next
  const isOpen = next !== 'closed'
  $('toggle-log').setAttribute('aria-pressed', String(isOpen))
  $('expand-log').setAttribute('aria-pressed', String(next === 'tall'))
  $('log-backdrop').hidden = !isOpen || desktopMQ.matches
  document.body.classList.toggle('sheet-open', isOpen && !desktopMQ.matches)
  syncStatusBar()
  if (isOpen) updateJumpButton()
}

function setSearchQuery(value) {
  searchQuery = value
  if ($('task-search').value !== value) $('task-search').value = value
  if ($('mobile-task-search').value !== value) $('mobile-task-search').value = value
  renderTasks()
}

function effectiveStatus(task) {
  if (selectedRun && task.id === selectedRun.entryId) return selectedRun.status
  return task.latest?.status || ''
}

function collectGroups() {
  const map = new Map()
  for (const task of tasks) {
    let group = map.get(task.groupId)
    if (!group) {
      group = { id: task.groupId, name: task.group, icon: task.groupIcon, count: 0 }
      map.set(task.groupId, group)
    }
    group.count += 1
  }
  return Array.from(map.values())
}

function findPrimaryActivityTask() {
  if (selectedRun) {
    const task = tasks.find((item) => item.id === selectedRun.entryId)
    if (task) return { task, run: selectedRun }
  }
  const running = tasks.find((item) => item.latest?.status === 'running')
  if (running) return { task: running, run: running.latest }
  let newest = null
  for (const task of tasks) {
    if (task.latest && (!newest || task.latest.id > newest.run.id)) {
      newest = { task, run: task.latest }
    }
  }
  return newest
}

function updateIndicators() {
  const anyRunning =
    selectedRun?.status === 'running' ||
    tasks.some((task) => task.id !== selectedRun?.entryId && task.latest?.status === 'running')
  $('log-running-dot').hidden = !anyRunning

  const active = findPrimaryActivityTask()
  const dot = $('mobile-bar-dot')
  const title = $('mobile-bar-title')
  const sub = $('mobile-bar-sub')
  const stopBtn = $('mobile-bar-stop')

  if (!active) {
    dot.dataset.status = 'idle'
    title.textContent = '执行日志'
    sub.textContent = '运行入口后在此查看输出'
    stopBtn.hidden = true
    return
  }

  const status = active.run.status
  dot.dataset.status = status || 'idle'
  title.textContent = active.task.name

  if (status === 'running') {
    sub.textContent = '正在运行 · 点击查看实时输出'
    stopBtn.hidden = false
    stopBtn.disabled = stoppingRuns.has(active.run.id)
  } else {
    const parts = [statusNames[status] || '查看日志']
    if (selectedRun && active.task.id === selectedRun.entryId) {
      if (Number.isFinite(selectedRun.durationMs)) parts.push(`${(selectedRun.durationMs / 1000).toFixed(1)} 秒`)
      if (selectedRun.exitCode >= 0) parts.push(`退出码 ${selectedRun.exitCode}`)
    }
    sub.textContent = parts.join(' · ')
    stopBtn.hidden = true
  }
}

function renderRunSwitcher() {
  const switcher = $('run-switcher')
  const withRuns = tasks.filter((task) => task.latest || (selectedRun && task.id === selectedRun.entryId))
  if (withRuns.length === 0) {
    switcher.hidden = true
    switcher.replaceChildren()
    return
  }
  switcher.hidden = false
  const options = withRuns.map((task) => {
    const opt = document.createElement('option')
    opt.value = String(task.id)
    const status = effectiveStatus(task)
    opt.textContent = status ? `${task.name} · ${statusNames[status]}` : task.name
    if (selectedRun && task.id === selectedRun.entryId) opt.selected = true
    return opt
  })
  if (!selectedRun) {
    const placeholder = document.createElement('option')
    placeholder.value = ''
    placeholder.textContent = '选择任务'
    placeholder.selected = true
    options.unshift(placeholder)
  }
  switcher.replaceChildren(...options)
}

function renderNavigation(groups) {
  if (activeGroupId !== 0 && !groups.some((g) => g.id === activeGroupId)) {
    activeGroupId = 0
  }

  $('nav-all-count').textContent = String(tasks.length)
  $('nav-all').setAttribute('aria-current', activeGroupId === 0 ? 'page' : 'false')
  $('sidebar-folders-label').hidden = groups.length === 0

  const sidebarNav = $('sidebar-groups')
  const sidebarItems = groups.map((group) => {
    const btn = document.createElement('button')
    btn.type = 'button'
    btn.className = 'nav-item'
    btn.setAttribute('aria-current', activeGroupId === group.id ? 'page' : 'false')

    const icon = document.createElement('span')
    icon.className = 'nav-icon'
    icon.setAttribute('aria-hidden', 'true')
    renderIconInto(icon, group.icon, `/api/groups/${group.id}/icon`)

    const name = document.createElement('span')
    name.className = 'nav-name'
    name.textContent = group.name

    const count = document.createElement('span')
    count.className = 'nav-count'
    count.textContent = String(group.count)

    btn.append(icon, name, count)
    btn.addEventListener('click', () => selectGroup(group.id))
    return btn
  })
  sidebarNav.replaceChildren(...sidebarItems)

  // Mobile folder chips
  const mobileGroups = $('mobile-groups')
  mobileGroups.hidden = groups.length <= 1
  if (groups.length > 1) {
    const chips = []

    const allChip = document.createElement('button')
    allChip.type = 'button'
    allChip.className = 'folder-chip'
    allChip.setAttribute('aria-pressed', String(activeGroupId === 0))
    const allIcon = document.createElement('span')
    allIcon.className = 'chip-icon'
    allIcon.setAttribute('aria-hidden', 'true')
    allIcon.append(createSvg(uiPaths.layers))
    const allLabel = document.createElement('span')
    allLabel.textContent = '全部'
    const allCount = document.createElement('span')
    allCount.className = 'chip-count'
    allCount.textContent = String(tasks.length)
    allChip.append(allIcon, allLabel, allCount)
    allChip.addEventListener('click', () => selectGroup(0))
    chips.push(allChip)

    for (const group of groups) {
      const chip = document.createElement('button')
      chip.type = 'button'
      chip.className = 'folder-chip'
      chip.setAttribute('aria-pressed', String(activeGroupId === group.id))

      const chipIcon = document.createElement('span')
      chipIcon.className = 'chip-icon'
      chipIcon.setAttribute('aria-hidden', 'true')
      renderIconInto(chipIcon, group.icon, `/api/groups/${group.id}/icon`)

      const chipLabel = document.createElement('span')
      chipLabel.textContent = group.name

      const chipCount = document.createElement('span')
      chipCount.className = 'chip-count'
      chipCount.textContent = String(group.count)

      chip.append(chipIcon, chipLabel, chipCount)
      chip.addEventListener('click', () => selectGroup(group.id))
      chips.push(chip)
    }
    mobileGroups.replaceChildren(...chips)
  } else {
    mobileGroups.replaceChildren()
  }

  const activeGroup = groups.find((g) => g.id === activeGroupId)
  $('view-title').textContent = activeGroup ? activeGroup.name : '全部入口'

  const sortBtn = $('sort-toggle')
  sortBtn.hidden = activeGroupId !== 0 || tasks.length === 0
  sortBtn.setAttribute('aria-pressed', String(sortMode === 'frequency'))
  sortBtn.title = sortMode === 'frequency' ? '当前：按使用频率（点击按分组排列）' : '当前：按分组排列（点击按使用频率）'
}

function selectGroup(groupId) {
  activeGroupId = groupId
  if (searchQuery) {
    searchQuery = ''
    $('task-search').value = ''
    $('mobile-task-search').value = ''
  }
  renderTasks()
}

function buildSections() {
  const query = searchQuery.trim().toLocaleLowerCase()
  const filtered = tasks.filter((task) => {
    if (activeGroupId !== 0 && task.groupId !== activeGroupId) return false
    if (!query) return true
    return `${task.name} ${task.group}`.toLocaleLowerCase().includes(query)
  })

  if (filtered.length === 0) return []

  if (sortMode === 'frequency' && activeGroupId === 0) {
    const sorted = [...filtered].sort((a, b) => {
      if ((b.clickCount || 0) !== (a.clickCount || 0)) return (b.clickCount || 0) - (a.clickCount || 0)
      return (b.lastClickedAt || '').localeCompare(a.lastClickedAt || '')
    })
    return [{ title: '按使用频率', tasks: sorted, showGroupInMeta: true }]
  }

  const byGroup = new Map()
  for (const task of filtered) {
    let bucket = byGroup.get(task.groupId)
    if (!bucket) {
      bucket = { title: task.group, tasks: [], showGroupInMeta: false }
      byGroup.set(task.groupId, bucket)
    }
    bucket.tasks.push(task)
  }
  return Array.from(byGroup.values())
}

function createTile(task, showGroupInMeta) {
  const status = effectiveStatus(task)
  const isRunning = status === 'running'
  const isPending = pending.has(task.id)
  const hasLog = Boolean(task.latest || (selectedRun && selectedRun.entryId === task.id))

  const card = document.createElement('article')
  card.className = 'tile'
  card.dataset.color = task.color || 'blue'
  card.tabIndex = 0
  card.setAttribute('role', 'button')
  card.setAttribute('aria-label', isRunning ? `查看正在运行的 ${task.name}` : `运行 ${task.name}`)
  card.toggleAttribute('data-selected', Boolean(selectedRun && task.id === selectedRun.entryId))
  card.toggleAttribute('data-pending', isPending)

  const activateTile = () => {
    if (isPending) return
    if (isRunning && (task.latest || selectedRun?.entryId === task.id)) {
      watchRun(task, selectedRun?.entryId === task.id ? selectedRun : task.latest)
      return
    }
    runTask(task)
  }

  card.addEventListener('click', activateTile)
  card.addEventListener('keydown', (event) => {
    if (event.target !== card) return
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      activateTile()
    }
  })

  // Top row: icon + circular quick actions
  const top = document.createElement('div')
  top.className = 'tile-top'

  const iconEl = document.createElement('div')
  iconEl.className = 'tile-icon'
  iconEl.setAttribute('aria-hidden', 'true')
  renderIconInto(iconEl, task.icon, `/api/tasks/${task.id}/icon`)

  const actions = document.createElement('div')
  actions.className = 'tile-actions'

  if (isRunning) {
    const runId = selectedRun?.entryId === task.id ? selectedRun.id : task.latest?.id
    const stopBtn = document.createElement('button')
    stopBtn.type = 'button'
    stopBtn.className = 'tile-circle tile-stop'
    stopBtn.title = '停止运行'
    stopBtn.setAttribute('aria-label', `停止 ${task.name}`)
    stopBtn.disabled = !runId || stoppingRuns.has(runId)
    stopBtn.append(createSvg(uiPaths.stop))
    stopBtn.addEventListener('click', (event) => {
      event.stopPropagation()
      if (runId) stopRunById(runId)
    })
    actions.append(stopBtn)
  } else {
    const playBtn = document.createElement('button')
    playBtn.type = 'button'
    playBtn.className = 'tile-circle tile-play'
    playBtn.title = '运行入口'
    playBtn.setAttribute('aria-label', `运行 ${task.name}`)
    playBtn.disabled = isPending
    playBtn.append(createSvg(uiPaths.play))
    playBtn.addEventListener('click', (event) => {
      event.stopPropagation()
      if (!isPending) runTask(task)
    })
    actions.append(playBtn)
  }

  if (hasLog) {
    const logBtn = document.createElement('button')
    logBtn.type = 'button'
    logBtn.className = 'tile-circle tile-log'
    logBtn.title = '查看日志'
    logBtn.setAttribute('aria-label', `查看 ${task.name} 的日志`)
    logBtn.append(createSvg(uiPaths.terminal))
    logBtn.addEventListener('click', (event) => {
      event.stopPropagation()
      watchRun(task, selectedRun?.entryId === task.id ? selectedRun : task.latest)
    })
    actions.append(logBtn)
  }

  top.append(iconEl, actions)

  // Bottom block: title + usage / status badge
  const bottom = document.createElement('div')
  bottom.className = 'tile-bottom'

  const title = document.createElement('h3')
  title.className = 'tile-title'
  title.textContent = task.name

  const footer = document.createElement('div')
  footer.className = 'tile-footer'

  const meta = document.createElement('span')
  meta.className = 'tile-meta'
  const count = Number.isFinite(task.clickCount) ? task.clickCount : 0
  const wfTag = task.entryKind === 'workflow'
    ? `${task.workflowMode === 'parallel' ? '并行' : '串行'}工作流 · ${task.stepCount || 0}步`
    : ''
  if (wfTag) {
    meta.textContent = showGroupInMeta ? `${wfTag} · ${task.group}` : `${wfTag} · ${count} 次`
  } else {
    meta.textContent = showGroupInMeta ? `${task.group} · ${count} 次` : `使用 ${count} 次`
  }
  footer.append(meta)

  if (status) {
    const badge = document.createElement('button')
    badge.type = 'button'
    badge.className = 'tile-badge'
    badge.dataset.status = status
    badge.textContent = statusNames[status] || status
    badge.title = '查看执行日志'
    badge.addEventListener('click', (event) => {
      event.stopPropagation()
      watchRun(task, selectedRun?.entryId === task.id ? selectedRun : task.latest)
    })
    footer.append(badge)
  }

  bottom.append(title, footer)
  card.append(top, bottom)
  return card
}

function renderTasks() {
  const groups = collectGroups()
  renderNavigation(groups)
  renderRunSwitcher()

  const hasTasks = tasks.length > 0
  const query = searchQuery.trim()
  $('search-wrap').hidden = !hasTasks && !query
  $('mobile-search-wrap').hidden = !hasTasks && !query

  const sections = buildSections()
  const container = $('task-sections')
  const isEmpty = sections.length === 0
  $('empty').hidden = !isEmpty
  $('clear-search').hidden = !query

  if (isEmpty) {
    $('empty-title').textContent = query && hasTasks ? '没有匹配的入口' : '暂无远程入口'
    $('empty-description').textContent = query && hasTasks
      ? '换个关键词试试，或清除搜索条件。'
      : '在桌面端编辑入口并开启「允许远程执行」，就会自动出现在这里。'
    container.replaceChildren()
  } else {
    const hideSingleHeader = activeGroupId !== 0 && sections.length === 1
    const blocks = sections.map((sec) => {
      const block = document.createElement('div')
      block.className = 'section-block'

      if (!hideSingleHeader) {
        const header = document.createElement('div')
        header.className = 'section-header'
        const h2 = document.createElement('h2')
        h2.className = 'section-title'
        h2.textContent = sec.title
        const count = document.createElement('span')
        count.className = 'section-count'
        count.textContent = String(sec.tasks.length)
        header.append(h2, count)
        block.append(header)
      }

      const grid = document.createElement('div')
      grid.className = 'tile-grid'
      grid.append(...sec.tasks.map((task) => createTile(task, sec.showGroupInMeta)))
      block.append(grid)
      return block
    })
    container.replaceChildren(...blocks)
  }

  updateIndicators()
}

async function refreshTasks(manual = false) {
  if (!authorization) return
  clearTimeout(listTimer)
  listRequest?.abort()
  const controller = new AbortController()
  listRequest = controller
  if (manual) $('refresh').classList.add('is-spinning')
  try {
    const next = await request('/api/tasks', { signal: controller.signal })
    if (controller.signal.aborted) return
    if (JSON.stringify(next) !== JSON.stringify(tasks) || !$('task-sections').children.length) {
      tasks = next
      renderTasks()
    }
    if (selectedRun && !tasks.some(({ id }) => id === selectedRun.entryId)) {
      logRequest?.abort()
      resetLog('任务的远程授权已取消。')
      renderTasks()
    }
    setConnection(true)
    if (listOffline) message('task-error')
    listOffline = false
  } catch {
    if (!controller.signal.aborted) {
      setConnection(false)
      listOffline = true
      message('task-error', '无法刷新入口列表，请确认执行电脑在线并保持控制台开启。')
    }
  } finally {
    if (manual) $('refresh').classList.remove('is-spinning')
    if (!controller.signal.aborted && authorization) listTimer = setTimeout(() => refreshTasks(false), 5000)
  }
}

async function runTask(task) {
  if (pending.has(task.id)) return
  pending.add(task.id)
  renderTasks()
  message('task-error')
  try {
    const run = await request(`/api/tasks/${task.id}/run`, { method: 'POST' })
    if (!authorization) return
    task.latest = run
    watchRun(task, run)
    refreshTasks(false)
  } catch (error) {
    message('task-error', error.message)
    refreshTasks(false)
  } finally {
    pending.delete(task.id)
    renderTasks()
  }
}

async function stopRunById(runId) {
  if (!runId || stoppingRuns.has(runId)) return
  stoppingRuns.add(runId)
  renderTasks()
  if (selectedRun?.id === runId) $('stop').disabled = true
  message('log-error')
  try {
    await request(`/api/runs/${runId}/stop`, { method: 'POST' })
    refreshTasks(false)
  } catch (error) {
    if (selectedRun?.id === runId) message('log-error', error.message)
    else message('task-error', error.message)
  } finally {
    stoppingRuns.delete(runId)
    if (selectedRun?.id === runId) $('stop').disabled = false
    renderTasks()
  }
}

function showRun(state) {
  const log = $('log')
  const atBottom = log.hidden || nearLogEnd()
  $('log-empty').hidden = true
  log.hidden = false
  const text = (state.truncated ? '… 较早的日志已截断 …\n' : '') + (state.log || state.message || '等待任务输出…')
  if (text !== log.textContent) {
    log.textContent = text
    if (atBottom) log.scrollTop = log.scrollHeight
  }

  const statusBadge = $('run-status')
  statusBadge.hidden = false
  statusBadge.dataset.status = state.status
  statusBadge.textContent = statusNames[state.status] || state.status

  const details = []
  if (state.status !== 'running') {
    if (Number.isFinite(state.durationMs)) details.push(`${(state.durationMs / 1000).toFixed(1)} 秒`)
    if (state.exitCode >= 0) details.push(`退出码 ${state.exitCode}`)
  }
  const detailsEl = $('run-details')
  detailsEl.textContent = details.join(' · ')
  detailsEl.hidden = details.length === 0

  $('stop').hidden = state.status !== 'running'
  $('stop').disabled = stoppingRuns.has(state.id)
  $('copy-log').hidden = !state.log
  updateJumpButton()
  updateIndicators()
}

function nearLogEnd() {
  const log = $('log')
  if (!log.clientHeight) return true
  return log.scrollHeight - log.scrollTop - log.clientHeight < 40
}

function updateJumpButton() {
  $('jump-end').hidden = $('log').hidden || nearLogEnd()
}

function setCopyFeedback(copied) {
  const btn = $('copy-log')
  btn.replaceChildren(createSvg(copied ? uiPaths.check : uiPaths.copy))
  btn.title = copied ? '已复制' : '复制日志'
  btn.setAttribute('aria-label', copied ? '已复制' : '复制日志')
}

function resetLog(reason = '') {
  selectedRun = null
  $('run-status').hidden = true
  $('run-details').hidden = true
  $('log-empty').hidden = false
  $('log').hidden = true
  $('log').textContent = ''
  $('stop').hidden = true
  $('copy-log').hidden = true
  $('jump-end').hidden = true
  message('log-error', reason)
  renderRunSwitcher()
  updateIndicators()
}

async function watchRun(task, run) {
  if (!run) return
  logRequest?.abort()
  const controller = new AbortController()
  logRequest = controller
  clearTimeout(copyTimer)
  setCopyFeedback(false)
  $('copy-notice').textContent = ''
  selectedRun = { ...run, entryId: task.id }
  $('log').textContent = ''
  $('stop').disabled = false
  if (logState === 'closed') setLogState('open')
  showRun(selectedRun)
  renderTasks()
  message('log-error')

  let version = 0
  while (!controller.signal.aborted && authorization) {
    try {
      const state = await request(`/api/runs/${run.id}?since=${version}`, { signal: controller.signal })
      if (controller.signal.aborted) return
      if (!state) continue
      version = state.version
      const statusChanged = selectedRun?.status !== state.status
      selectedRun = state
      showRun(state)
      if (statusChanged) renderTasks()
      message('log-error')
      if (state.status !== 'running') {
        refreshTasks(false)
        return
      }
      await new Promise((resolve) => setTimeout(resolve, 180))
    } catch (error) {
      if (controller.signal.aborted) return
      message('log-error', error.status === 404 ? error.message : '日志连接已中断，正在重连…')
      if (error.status === 404) {
        resetLog(error.message)
        refreshTasks(false)
        return
      }
      await new Promise((resolve) => setTimeout(resolve, 1400))
    }
  }
}

async function connect(code, duration = '', scanned = false) {
  $('connect').disabled = true
  $('remember').disabled = true
  authorization = code
  message('login-error')
  try {
    const list = await request('/api/tasks')
    if (authorization !== code) return
    tasks = list
    storedCode(code.startsWith('Bearer ') ? code.slice(7) : '')
    $('device-message').textContent = '在此个人设备上自动连接？'
    $('device-prompt').hidden = !scanned
    if (duration) {
      setDuration($('device-duration'), duration)
      await rememberDevice(duration)
    }
    if (!authorization) return
    $('access-code').value = ''
    setCodeVisibility(false)
    $('login').hidden = true
    $('console').hidden = false
    activeGroupId = 0
    searchQuery = ''
    $('task-search').value = ''
    $('mobile-task-search').value = ''
    resetLog()
    setLogState(desktopMQ.matches ? 'open' : 'closed')
    message('task-error')
    listOffline = false
    renderTasks()
    setConnection(true)
    listTimer = setTimeout(() => refreshTasks(false), 5000)
  } catch (error) {
    if (authorization === code) disconnect(error.status ? error.message : '连接失败，请确认电脑在线且控制台已开启。')
  } finally {
    $('connect').disabled = false
    $('remember').disabled = false
  }
}

// Both entry points use the same custom menu. The QR prompt has its own
// separate "仅本次" action, so it only offers the persistent durations here.
const durationPopup = $('duration-popup')
const durationItems = Array.from($('duration-menu').children)
const durationLayout = new ResizeObserver(positionDurationMenu)
let durationTrigger

function setDuration(trigger, value) {
  const item = durationItems.find((option) => option.value === value)
  trigger.value = value
  trigger.querySelector('span').textContent = item.textContent
  trigger.setAttribute('aria-label', '记住此设备，' + item.textContent)
  $(trigger.getAttribute('aria-describedby')).textContent = value === 'long'
    ? '使用时自动续期，连续 180 天未使用或满一年需重新验证。'
    : value ? '授权有效期为 ' + value + ' 天，到期后需重新验证。' : '仅在当前标签页保持连接，适合共用设备。'
}

function positionDurationMenu() {
  if (!durationPopup.open) return
  const anchor = durationTrigger.getBoundingClientRect()
  const viewport = window.visualViewport
  const left = (viewport?.offsetLeft || 0) + 12
  const top = (viewport?.offsetTop || 0) + 12
  const width = (viewport?.width || innerWidth) - 24
  const height = (viewport?.height || innerHeight) - 24
  const style = durationPopup.style
  style.maxWidth = width + 'px'
  style.maxHeight = height + 'px'
  const menuHeight = durationPopup.offsetHeight
  const above = anchor.bottom + 6 + menuHeight > top + height && anchor.top - top > top + height - anchor.bottom
  const y = above ? anchor.top - 6 - menuHeight : anchor.bottom + 6
  style.left = Math.max(left, Math.min(anchor.right, left + width) - durationPopup.offsetWidth) + 'px'
  style.top = Math.max(top, Math.min(y, top + height - menuHeight)) + 'px'
  durationPopup.classList.toggle('above', above)
}

function openDurationMenu(trigger) {
  durationTrigger = trigger
  trigger.setAttribute('aria-expanded', 'true')
  for (const item of durationItems) {
    item.hidden = !item.value && trigger.id === 'device-duration'
    item.setAttribute('aria-checked', String(item.value === trigger.value))
    item.tabIndex = item.value === trigger.value ? 0 : -1
  }
  durationPopup.showModal()
  durationLayout.observe(trigger.closest('.login-screen, .device-prompt'))
  positionDurationMenu()
  durationItems.find((item) => item.value === trigger.value).focus()
}

for (const item of durationItems) {
  item.prepend(createSvg(uiPaths.check))
  item.addEventListener('click', () => {
    setDuration(durationTrigger, item.value)
    durationPopup.close()
  })
}

for (const trigger of [$('remember'), $('device-duration')]) {
  setDuration(trigger, trigger.value)
  trigger.addEventListener('click', () => openDurationMenu(trigger))
  trigger.addEventListener('keydown', (event) => {
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
    event.preventDefault()
    openDurationMenu(trigger)
  })
}

durationPopup.addEventListener('close', () => {
  durationLayout.disconnect()
  durationTrigger.setAttribute('aria-expanded', 'false')
  if (durationTrigger.getClientRects().length) durationTrigger.focus({ preventScroll: true })
})
durationPopup.addEventListener('click', (event) => {
  if (event.target === durationPopup) durationPopup.close()
})
durationPopup.addEventListener('keydown', (event) => {
  event.stopPropagation()
  const items = durationItems.filter((item) => !item.hidden)
  const index = items.indexOf(document.activeElement)
  const next = {
    ArrowDown: (index + 1) % items.length,
    ArrowUp: (index + items.length - 1) % items.length,
    Home: 0,
    End: items.length - 1,
  }[event.key]
  if (Number.isInteger(next)) {
    event.preventDefault()
    items[next].focus()
  }
})
window.addEventListener('resize', positionDurationMenu)
window.visualViewport?.addEventListener('resize', positionDurationMenu)
window.visualViewport?.addEventListener('scroll', positionDurationMenu)
document.addEventListener('scroll', positionDurationMenu, true)

// Event Listeners
$('login-form').addEventListener('submit', (event) => {
  event.preventDefault()
  const code = $('access-code').value.trim()
  if (code && !$('connect').disabled) connect('Bearer ' + code, $('remember').value)
})
$('toggle-code').addEventListener('click', () => setCodeVisibility($('access-code').type === 'password'))

$('nav-all').addEventListener('click', () => selectGroup(0))
$('logout-desktop').addEventListener('click', logout)
$('logout-mobile').addEventListener('click', logout)
$('save-device').addEventListener('click', () => rememberDevice($('device-duration').value))
$('skip-device').addEventListener('click', () => { $('device-prompt').hidden = true })
$('retry').addEventListener('click', () => {
  if (!$('connect').disabled) restoreConnection()
})
window.addEventListener('storage', (event) => {
  if (event.key === deviceKey && authorization.startsWith('Device ') && authorization !== deviceAuth()) {
    disconnect('设备授权已更改。')
  }
})
$('theme-toggle-desktop').addEventListener('click', cycleTheme)
$('theme-toggle-mobile').addEventListener('click', cycleTheme)
$('refresh').addEventListener('click', () => refreshTasks(true))

$('sort-toggle').addEventListener('click', () => {
  sortMode = sortMode === 'group' ? 'frequency' : 'group'
  renderTasks()
})

$('toggle-log').addEventListener('click', () => {
  setLogState(logState === 'closed' ? 'open' : 'closed')
})
$('expand-log').addEventListener('click', () => {
  setLogState(logState === 'tall' ? 'open' : 'tall')
})
$('close-log').addEventListener('click', () => setLogState('closed'))
$('log-backdrop').addEventListener('click', () => setLogState('closed'))

const openMobileLog = () => {
  if (!selectedRun) {
    const primary = findPrimaryActivityTask()
    if (primary) {
      watchRun(primary.task, primary.run)
      return
    }
  }
  setLogState('open')
}
$('mobile-open-log').addEventListener('click', openMobileLog)
$('mobile-bar-expand').addEventListener('click', openMobileLog)
$('mobile-bar-stop').addEventListener('click', () => {
  const active = findPrimaryActivityTask()
  if (active?.run?.status === 'running') stopRunById(active.run.id)
})

$('task-search').addEventListener('input', (event) => setSearchQuery(event.target.value))
$('mobile-task-search').addEventListener('input', (event) => setSearchQuery(event.target.value))
$('clear-search').addEventListener('click', () => setSearchQuery(''))

$('run-switcher').addEventListener('change', (event) => {
  const entryId = Number(event.target.value)
  if (!entryId) return
  const task = tasks.find((item) => item.id === entryId)
  if (task?.latest) watchRun(task, task.latest)
})

$('log').addEventListener('scroll', updateJumpButton)
$('jump-end').addEventListener('click', () => {
  const log = $('log')
  log.scrollTop = log.scrollHeight
})

$('copy-log').addEventListener('click', async () => {
  const log = $('log')
  if (log.hidden) return
  try {
    if (navigator.clipboard) {
      await navigator.clipboard.writeText(log.textContent)
    } else {
      const selection = window.getSelection()
      const range = document.createRange()
      range.selectNodeContents(log)
      selection.removeAllRanges()
      selection.addRange(range)
      const copied = document.execCommand('copy')
      selection.removeAllRanges()
      if (!copied) throw new Error('Clipboard unavailable')
    }
    setCopyFeedback(true)
    $('copy-notice').textContent = '日志已复制'
    clearTimeout(copyTimer)
    copyTimer = setTimeout(() => setCopyFeedback(false), 1800)
  } catch {
    message('log-error', '浏览器未允许复制，请选中日志后手动复制。')
  }
})

$('stop').addEventListener('click', () => {
  if (selectedRun && selectedRun.status === 'running') stopRunById(selectedRun.id)
})

desktopMQ.addEventListener('change', () => {
  if (!$('console').hidden) {
    setLogState(logState)
  }
})

document.addEventListener('keydown', (event) => {
  if ($('console').hidden) return
  if (event.key === 'Escape') {
    if (!desktopMQ.matches && logState !== 'closed') {
      setLogState('closed')
      return
    }
    if (document.activeElement === $('task-search') || document.activeElement === $('mobile-task-search')) {
      setSearchQuery('')
      document.activeElement.blur()
    }
  }
  if ((event.key === 'k' && (event.metaKey || event.ctrlKey)) || (event.key === '/' && !/INPUT|TEXTAREA|SELECT/.test(document.activeElement?.tagName || ''))) {
    event.preventDefault()
    const input = desktopMQ.matches ? $('task-search') : $('mobile-task-search')
    if (!input.closest('[hidden]')) input.focus()
  }
})

function readCodeFromHash() {
  const hash = location.hash || ''
  if (!hash.startsWith('#')) return ''
  const params = new URLSearchParams(hash.slice(1))
  const code = (params.get('code') || '').trim()
  if (code) {
    try {
      history.replaceState(null, '', location.pathname + location.search)
    } catch {
      location.hash = ''
    }
  }
  return code
}

// Init
applyTheme(storedTheme())
window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', syncStatusBar)
window.addEventListener('pageshow', syncStatusBar)
$('login-host').textContent = location.host
$('workspace-host').textContent = location.host
$('mobile-host').textContent = location.host
if ('serviceWorker' in navigator && window.isSecureContext) {
  navigator.serviceWorker.register('/sw.js').catch(() => {})
}
async function restoreConnection(scanned = '') {
  const device = deviceAuth()
  if (device) {
    await connect(device)
    if (authorization || deviceAuth()) return
  }
  const code = scanned || storedCode()
  if (code) connect('Bearer ' + code, '', Boolean(scanned))
}
restoreConnection(readCodeFromHash())
