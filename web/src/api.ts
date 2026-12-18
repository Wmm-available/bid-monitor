export interface Settings {
  source_url: string
  live_enabled: boolean
  interval_ms: number
  timeout_seconds: number
  keyword: string
  days: number
  schedule_enabled: boolean
  schedule_time: string
  model: string
  base_url: string
  model_enabled: boolean
  key_configured: boolean
  smtp_host: string
  smtp_port: number
  smtp_user: string
  from: string
  recipients: string
  smtp_configured: boolean
}

export type RunStatus = 'queued' | 'running' | 'paused' | 'blocked' | 'partial' | 'completed' | 'failed' | 'cancelled'
export type RunMode = 'demo' | 'live'

export interface Run {
  id: number
  mode: RunMode
  status: RunStatus
  start_at: string
  end_at: string
  created_at: string
  keyword: string
  page: number
  notices: number
  details: number
  lots: number
  hits: number
  reviews: number
  gaps: number
  message: string
}

export type LotStatus = 'hit' | 'review' | 'miss'

export interface Lot {
  id: number
  notice_title: string
  url: string
  published: string
  lot_no: string
  title: string
  scope: string
  status: LotStatus
  evidence: string
  location: string
  reason: string
}

export interface RunLog {
  created_at: string
  message: string
}

const base = '/api/v1'

async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const response = await fetch(`${base}${path}`, options)
  if (!response.ok) {
    const body = await response.json().catch(() => null)
    throw new Error(typeof body?.error === 'string' ? body.error : `请求失败（HTTP ${response.status}）`)
  }
  if (response.status === 204) return undefined as T
  return response.json() as Promise<T>
}

function write<T>(path: string, body: object, method = 'POST') {
  return request<T>(path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export const api = {
  settings: (signal?: AbortSignal) => request<Settings>('/settings', { signal }),
  saveSettings: (settings: Settings) => write<Settings>('/settings', settings, 'PUT'),
  modelTest: () => write<{ message: string }>('/model/test', {}),
  runs: (signal?: AbortSignal) => request<Run[] | null>('/runs', { signal }),
  start: (mode: RunMode) => write<Run>('/runs', { mode }),
  pause: (id: number) => write<Run>(`/runs/${id}/pause`, {}),
  resume: (id: number) => write<Run>(`/runs/${id}/resume`, {}),
  eventsUrl: (id: number) => `${base}/runs/${id}/events`,
  logs: (id: number, signal?: AbortSignal) => request<RunLog[] | null>(`/runs/${id}/logs`, { signal }),
  lots: (id: number, signal?: AbortSignal) => request<Lot[] | null>(`/runs/${id}/lots`, { signal }),
  review: (id: number, status: 'hit' | 'miss', reason: string) => write<unknown>(`/lots/${id}/review`, { status, reason }),
  reportUrl: (id: number) => `${base}/runs/${id}/report.xlsx`,
  mailTest: (id: number) => write<{ message: string }>(`/runs/${id}/mail-test`, {}),
}

export function errorText(error: unknown): string {
  return error instanceof Error ? error.message : '操作失败，请稍后重试'
}
