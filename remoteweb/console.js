const $ = (id) => document.getElementById(id)
const statusNames = { running: '运行中', success: '执行成功', failed: '执行失败', stopped: '已停止' }
const codeKey = 'script-launcher-access-code'
let accessCode = ''
let tasks = []
let selectedRun = null
let logRequest
let listRequest
let listTimer
let copyTimer
let listOffline = false
const pending = new Set()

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

async function request(path, options = {}) {
  const code = accessCode
  const response = await fetch(path, {
    ...options,
    cache: 'no-store',
    headers: { Authorization: `Bearer ${code}` },
  })
  if (response.status === 204) return
  const body = await response.json()
  if (!response.ok) {
    if (response.status === 401 && accessCode && accessCode === code) disconnect(body.error)
    const error = new Error(body.error || '请求失败')
    error.status = response.status
    throw error
  }
  return body
}

function disconnect(reason = '') {
  clearTimeout(listTimer)
  clearTimeout(copyTimer)
  $('copy-log').textContent = '复制日志'
  listRequest?.abort()
  logRequest?.abort()
  accessCode = ''
  selectedRun = null
  tasks = []
  storedCode('')
  $('access-code').value = ''
  setCodeVisibility(false)
  $('console').hidden = true
  $('session').hidden = true
  $('login').hidden = false
  message('login-error', reason)
}

function setCodeVisibility(visible) {
  $('access-code').type = visible ? 'text' : 'password'
  $('toggle-code').textContent = visible ? '隐藏' : '显示'
  $('toggle-code').setAttribute('aria-pressed', String(visible))
}

function setConnection(online) {
  $('connection').textContent = online ? '已连接' : '连接中断'
  $('connection').toggleAttribute('data-offline', !online)
}

function setView(view) {
  $('console').dataset.view = view
  $('show-tasks').setAttribute('aria-pressed', String(view === 'tasks'))
  $('show-logs').setAttribute('aria-pressed', String(view === 'logs'))
  if (view === 'logs') updateJumpButton()
}

function action(label, onClick, variant = '') {
  const button = document.createElement('button')
  button.type = 'button'
  button.className = `button ${variant}`
  button.textContent = label
  button.addEventListener('click', onClick)
  return button
}

function renderTasks() {
  const query = $('task-search').value.trim().toLocaleLowerCase()
  const visibleTasks = tasks.filter((task) => `${task.name} ${task.group}`.toLocaleLowerCase().includes(query))
  $('search').hidden = tasks.length === 0 && !query
  $('task-count').textContent = query ? `${visibleTasks.length}/${tasks.length}` : String(tasks.length)
  $('empty').hidden = visibleTasks.length > 0
  $('empty-title').textContent = query && tasks.length ? '没有匹配的任务' : '暂无远程任务'
  $('empty-description').textContent = query && tasks.length ? '试试其他任务名称或分组。' : '在桌面端编辑入口并开启「允许远程执行」。'
  $('running-indicator').hidden = selectedRun?.status !== 'running' && !tasks.some((task) => task.id !== selectedRun?.entryId && task.latest?.status === 'running')
  const list = $('task-list')
  const focused = list.contains(document.activeElement) ? document.activeElement.dataset.taskAction : null
  const cards = visibleTasks.map((task) => {
    const card = document.createElement('article')
    card.className = 'task'
    card.toggleAttribute('data-selected', task.id === selectedRun?.entryId)

    const info = document.createElement('div')
    info.className = 'task-info'
    const title = document.createElement('h3')
    title.className = 'task-name'
    title.textContent = task.name
    const detail = document.createElement('p')
    detail.className = 'task-meta'
    const group = document.createElement('span')
    group.textContent = task.group
    detail.append(group)
    const state = task.id === selectedRun?.entryId ? selectedRun.status : task.latest?.status
    if (state) {
      const badge = document.createElement('span')
      badge.className = 'badge'
      badge.dataset.status = state
      badge.textContent = statusNames[state]
      detail.append(badge)
    }
    info.append(title, detail)

    const controls = document.createElement('div')
    controls.className = 'task-actions'
    if (task.latest) {
      const watch = action('查看日志', () => watchRun(task, task.latest), 'subtle')
      watch.dataset.taskAction = `watch-${task.id}`
      controls.append(watch)
    }
    const busy = pending.has(task.id) || task.latest?.status === 'running'
    const run = action(busy ? '运行中' : '运行', () => runTask(task), 'primary')
    run.disabled = busy
    run.dataset.taskAction = `run-${task.id}`
    controls.append(run)
    card.append(info, controls)
    return card
  })
  list.replaceChildren(...cards)
  if (focused) Array.from(list.querySelectorAll('[data-task-action]')).find((button) => button.dataset.taskAction === focused)?.focus({ preventScroll: true })
}

async function refreshTasks() {
  if (!accessCode) return
  clearTimeout(listTimer)
  listRequest?.abort()
  const controller = new AbortController()
  listRequest = controller
  try {
    const next = await request('/api/tasks', { signal: controller.signal })
    if (controller.signal.aborted) return
    if (JSON.stringify(next) !== JSON.stringify(tasks) || !$('task-list').children.length) {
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
  } catch (error) {
    if (!controller.signal.aborted) {
      setConnection(false)
      listOffline = true
      message('task-error', '无法刷新任务，请确认执行电脑在线并保持控制台开启。')
    }
  } finally {
    if (!controller.signal.aborted && accessCode) listTimer = setTimeout(refreshTasks, 5000)
  }
}

async function runTask(task) {
  if (pending.has(task.id)) return
  pending.add(task.id)
  renderTasks()
  message('task-error')
  try {
    const run = await request(`/api/tasks/${task.id}/run`, { method: 'POST' })
    if (!accessCode) return
    task.latest = run
    watchRun(task, run)
    refreshTasks()
  } catch (error) {
    message('task-error', error.message)
    refreshTasks()
  } finally {
    pending.delete(task.id)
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
  const details = []
  if (state.status !== 'running') {
    if (Number.isFinite(state.durationMs)) details.push(`${(state.durationMs / 1000).toFixed(1)} 秒`)
    if (state.exitCode >= 0) details.push(`退出码 ${state.exitCode}`)
  }
  $('status').hidden = false
  $('run-status').dataset.status = state.status
  if ($('run-status').textContent !== statusNames[state.status]) $('run-status').textContent = statusNames[state.status]
  if ($('run-details').textContent !== details.join(' · ')) $('run-details').textContent = details.join(' · ')
  $('stop').hidden = state.status !== 'running'
  $('copy-log').hidden = !state.log
  $('running-indicator').hidden = state.status !== 'running' && !tasks.some((task) => task.id !== selectedRun?.entryId && task.latest?.status === 'running')
  updateJumpButton()
}

function nearLogEnd() {
  const log = $('log')
  if (!log.clientHeight) return true
  return log.scrollHeight - log.scrollTop - log.clientHeight < 40
}

function updateJumpButton() {
  $('jump-end').hidden = $('log').hidden || nearLogEnd()
}

function resetLog(reason = '') {
  selectedRun = null
  $('execution-title').textContent = '执行日志'
  $('status').hidden = true
  $('log-empty').hidden = false
  $('log').hidden = true
  $('log').textContent = ''
  $('stop').hidden = true
  $('copy-log').hidden = true
  $('jump-end').hidden = true
  message('log-error', reason)
}

async function watchRun(task, run) {
  logRequest?.abort()
  const controller = new AbortController()
  logRequest = controller
  clearTimeout(copyTimer)
  $('copy-log').textContent = '复制日志'
  $('copy-notice').textContent = ''
  selectedRun = { ...run, entryId: task.id }
  $('execution-title').textContent = task.name
  $('log').textContent = ''
  $('stop').disabled = false
  setView('logs')
  showRun(run)
  renderTasks()
  message('log-error')
  $('execution-title').focus({ preventScroll: true })
  if (matchMedia('(max-width: 740px)').matches) $('show-logs').scrollIntoView({ block: 'nearest' })

  let version = 0
  while (!controller.signal.aborted && accessCode) {
    try {
      const state = await request(`/api/runs/${run.id}?since=${version}`, { signal: controller.signal })
      if (controller.signal.aborted) return
      if (!state) continue
      version = state.version
      const statusChanged = selectedRun.status !== state.status
      selectedRun = state
      showRun(state)
      if (statusChanged) renderTasks()
      message('log-error')
      if (state.status !== 'running') {
        refreshTasks()
        return
      }
      // Coalesce bursts of output while keeping the log responsive.
      await new Promise((resolve) => setTimeout(resolve, 180))
    } catch (error) {
      if (controller.signal.aborted) return
      message('log-error', error.status === 404 ? error.message : '日志连接已中断，正在重连…')
      if (error.status === 404) {
        resetLog(error.message)
        refreshTasks()
        return
      }
      await new Promise((resolve) => setTimeout(resolve, 1400))
    }
  }
}

async function connect(code) {
  $('connect').disabled = true
  accessCode = code
  message('login-error')
  try {
    tasks = await request('/api/tasks')
    storedCode(code)
    $('access-code').value = ''
    setCodeVisibility(false)
    $('login').hidden = true
    $('session').hidden = false
    $('console').hidden = false
    $('task-search').value = ''
    setView('tasks')
    resetLog()
    message('task-error')
    listOffline = false
    renderTasks()
    setConnection(true)
    listTimer = setTimeout(refreshTasks, 5000)
  } catch (error) {
    disconnect(error.status ? error.message : '连接失败，请确认地址正确且控制台已开启。')
  } finally {
    $('connect').disabled = false
  }
}

$('login-form').addEventListener('submit', (event) => {
  event.preventDefault()
  const code = $('access-code').value.trim()
  if (code && !$('connect').disabled) connect(code)
})
$('logout').addEventListener('click', () => disconnect())
$('refresh').addEventListener('click', refreshTasks)
$('toggle-code').addEventListener('click', () => setCodeVisibility($('access-code').type === 'password'))
$('task-search').addEventListener('input', renderTasks)
$('show-tasks').addEventListener('click', () => setView('tasks'))
$('show-logs').addEventListener('click', () => setView('logs'))
$('log').addEventListener('scroll', updateJumpButton)
$('jump-end').addEventListener('click', () => { $('log').scrollTop = $('log').scrollHeight })
$('copy-log').addEventListener('click', async () => {
  const log = $('log')
  try {
    if (navigator.clipboard) {
      if (log.hidden) return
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
    $('copy-log').textContent = '已复制'
    $('copy-notice').textContent = '日志已复制'
    clearTimeout(copyTimer)
    copyTimer = setTimeout(() => { $('copy-log').textContent = '复制日志' }, 1800)
  } catch {
    message('log-error', '浏览器未允许复制，请选中日志后手动复制。')
  }
})
$('stop').addEventListener('click', async () => {
  const run = selectedRun
  if (!run || run.status !== 'running') return
  $('stop').disabled = true
  message('log-error')
  try {
    await request(`/api/runs/${run.id}/stop`, { method: 'POST' })
  } catch (error) {
    if (selectedRun?.id === run.id) message('log-error', error.message)
  } finally {
    if (selectedRun?.id === run.id) $('stop').disabled = false
  }
})

$('login-host').textContent = location.host
$('workspace-host').textContent = location.host
const previousCode = storedCode()
if (previousCode) connect(previousCode)
