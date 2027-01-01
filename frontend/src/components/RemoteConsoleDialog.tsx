import { Browser, Clipboard } from '@wailsio/runtime'
import { Copy, ExternalLink, RefreshCw } from 'lucide-react'
import { useEffect, useState } from 'react'
import * as LauncherService from '../../bindings/scriptlauncher/launcherservice'
import type { RemoteAddress, RemoteEndpoint } from '../../bindings/scriptlauncher/models'
import { errorMessage } from '../lib/utils'
import { Button } from './ui/button'
import { Dialog, DialogContent } from './ui/dialog'

const networks = [{ key: 'tailscale', label: 'Tailscale' }, { key: 'lan', label: '局域网' }] as const
const accessCodeModes = [
  { value: 'fixed', label: '固定', description: '首次生成后保存在本机，重启后继续使用。' },
  { value: 'random', label: '随机', description: '每次开启控制台时生成新访问码。' },
] as const
type AccessCodeMode = typeof accessCodeModes[number]['value']

export function RemoteConsoleDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const [addresses, setAddresses] = useState<RemoteAddress[]>([])
  const [endpoints, setEndpoints] = useState<RemoteEndpoint[]>([])
  const [selected, setSelected] = useState({ tailscale: '', lan: '' })
  const [port, setPort] = useState('8787')
  const [accessCodeMode, setAccessCodeMode] = useState<AccessCodeMode>('fixed')
  const [busy, setBusy] = useState(false)
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [revealed, setRevealed] = useState<string | null>(null)

  const refresh = async () => {
    setError('')
    setBusy(true)
    try {
      const state = await LauncherService.GetRemoteConsoleState()
      setAddresses(state.addresses ?? [])
      setEndpoints(state.endpoints ?? [])
      setAccessCodeMode(state.accessCodeMode === 'random' ? 'random' : 'fixed')
      setLoaded(true)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  useEffect(() => {
    if (!open) return
    setNotice('')
    setRevealed(null)
    void refresh()
  }, [open])

  const changeAccessCodeMode = async (mode: AccessCodeMode) => {
    setError('')
    setNotice('')
    setBusy(true)
    try {
      await LauncherService.SetRemoteAccessCodeMode(mode)
      setAccessCodeMode(mode)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const start = async (event: React.FormEvent) => {
    event.preventDefault()
    setError('')
    setNotice('')
    setBusy(true)
    try {
      const targets = addresses.filter(({ network, ip }) => (network === 'lan' || network === 'tailscale') && selected[network] === ip).map(({ ip }) => ip)
      setEndpoints(await LauncherService.StartRemoteConsole(targets, Number(port)) ?? [])
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const stop = async () => {
    setError('')
    setNotice('')
    setBusy(true)
    try {
      await LauncherService.StopRemoteConsole()
      setEndpoints([])
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const copy = async (text: string, label: string) => {
    setError('')
    try {
      await Clipboard.SetText(text)
      setNotice(`已复制${label}`)
    } catch (err) {
      setError(errorMessage(err))
    }
  }

  const active = endpoints.length > 0
  const ready = networks.some(({ key }) => addresses.some((address) => address.network === key && address.ip === selected[key]))

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="远程控制台" description="通过浏览器运行已授权的脚本。请保持这台电脑在线，Script Launcher 保持运行。">
        <div className="mb-4 flex items-center justify-between gap-2 text-sm">
          <span className={active ? 'text-emerald-700 dark:text-emerald-400' : 'text-slate-500 dark:text-slate-400'}>
            {loaded ? (active ? '控制台已开启' : '控制台已关闭') : '正在读取网络状态…'}
          </span>
          <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={refresh}><RefreshCw className="size-3.5" />刷新网络</Button>
        </div>
        {active ? (
          <div className="space-y-4">
            <p className="text-xs text-slate-500 dark:text-slate-400">访问码模式：{accessCodeMode === 'fixed' ? '固定' : '随机'}。关闭控制台后可切换。</p>
            {endpoints.map((endpoint) => (
              <section key={endpoint.url} className="space-y-2 rounded-xl border border-slate-200 p-3 dark:border-slate-700">
                <h3 className="text-sm font-semibold">{endpoint.network === 'lan' ? '局域网' : 'Tailscale'}</h3>
                <div className="flex items-center justify-between gap-2">
                  <code className="min-w-0 break-all text-sm">{endpoint.url}</code>
                  <Button type="button" size="sm" variant="secondary" onClick={() => copy(endpoint.url, '访问地址')}><Copy className="size-3" />复制地址</Button>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <input className="field-input min-w-0 flex-1 font-mono text-xs" aria-label="访问码" type={revealed === endpoint.url ? 'text' : 'password'} readOnly value={endpoint.accessCode} />
                  <Button type="button" size="sm" variant="ghost" onClick={() => setRevealed((current) => current === endpoint.url ? null : endpoint.url)}>{revealed === endpoint.url ? '隐藏' : '显示'}</Button>
                  <Button type="button" size="sm" variant="secondary" onClick={() => copy(endpoint.accessCode, '访问码')}><Copy className="size-3" />复制访问码</Button>
                </div>
                <Button type="button" size="sm" variant="ghost" onClick={() => Browser.OpenURL(endpoint.url).catch((err) => setError(errorMessage(err)))}><ExternalLink className="size-3" />在浏览器打开</Button>
              </section>
            ))}
            <p className="text-xs leading-5 text-slate-500 dark:text-slate-400">关闭后立即撤销网页访问。已经启动的任务可在桌面执行日志中停止。</p>
            <div className="flex justify-end"><Button type="button" variant="danger" disabled={busy} onClick={stop}>关闭控制台</Button></div>
          </div>
        ) : (
          <form className="space-y-4" onSubmit={start}>
            {networks.map(({ key, label }) => {
              const available = addresses.filter((address) => address.network === key)
              return (
                <div key={key}>
                  <label className="field-label" htmlFor={`remote-${key}`}>{label}地址</label>
                  <select id={`remote-${key}`} className="field-input" value={available.some(({ ip }) => ip === selected[key]) ? selected[key] : ''} disabled={!available.length || busy} onChange={(event) => setSelected((current) => ({ ...current, [key]: event.target.value }))}>
                    <option value="">{available.length ? '不启用' : key === 'tailscale' ? '未检测到 Tailscale IPv4 地址' : '未检测到可用的局域网地址'}</option>
                    {available.map(({ ip, interface: adapter }) => <option key={ip} value={ip}>{ip} · {adapter}</option>)}
                  </select>
                </div>
              )
            })}
            <div>
              <label className="field-label" htmlFor="remote-port">端口</label>
              <input id="remote-port" className="field-input" required type="number" min={1024} max={65535} step={1} value={port} disabled={busy} onChange={(event) => setPort(event.target.value)} />
            </div>
            <fieldset disabled={busy || !loaded}>
              <legend className="field-label">访问码模式</legend>
              <div className="grid grid-cols-2 gap-2">
                {accessCodeModes.map(({ value, label, description }) => (
                  <label key={value} className="flex cursor-pointer items-start gap-2 rounded-xl border border-slate-200 p-3 has-[:checked]:border-sky-500 has-[:checked]:bg-sky-50 dark:border-slate-700 dark:has-[:checked]:border-sky-500 dark:has-[:checked]:bg-sky-500/10">
                    <input className="mt-0.5 accent-sky-600" name="remote-code-mode" type="radio" value={value} checked={accessCodeMode === value} onChange={() => changeAccessCodeMode(value)} />
                    <span>
                      <span className="block text-sm font-medium">{label}</span>
                      <span className="mt-1 block text-xs leading-5 text-slate-500 dark:text-slate-400">{description}</span>
                    </span>
                  </label>
                ))}
              </div>
            </fieldset>
            <p className="text-xs leading-5 text-slate-500 dark:text-slate-400">局域网 HTTP 会明文传输访问码和日志，请只在可信网络开启。</p>
            <div className="flex justify-end"><Button type="submit" disabled={!ready || busy}>开启控制台</Button></div>
          </form>
        )}
        {notice && <p role="status" className="mt-3 text-sm text-emerald-700 dark:text-emerald-400">{notice}</p>}
        {error && <p role="alert" className="mt-3 text-sm text-red-600 dark:text-red-400">{error}</p>}
      </DialogContent>
    </Dialog>
  )
}
