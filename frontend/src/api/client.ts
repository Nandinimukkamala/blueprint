import type { z } from 'zod'
import { analysisSchema, modelSchema } from './validate'
import type {
  AgentRun, Annotations, Baseline, DocumentContent, ManualItem, Selection, Analysis, ArtifactFull, ArtifactInfo, AuthResponse, Chunk, Doc, EvidenceDetail, GapReport, HistoryEntry, ModelDiff, Override, Project, ProjectModel, Prototype, Review, Skill, Usage, User,
} from './types'

const TOKEN_KEY = 'blueprint.token'
let token: string | null = null
let onUnauthorized: () => void = () => {}

// Token lives in memory; sessionStorage restores it after a reload (cleared when the tab closes).
export function loadToken(): string | null {
  if (token) return token
  try { token = sessionStorage.getItem(TOKEN_KEY) } catch { /* storage blocked: memory only */ }
  return token
}
export function setToken(t: string | null): void {
  token = t
  try { if (t) sessionStorage.setItem(TOKEN_KEY, t); else sessionStorage.removeItem(TOKEN_KEY) } catch { /* ignore */ }
}
export function setUnauthorizedHandler(f: () => void): void { onUnauthorized = f }

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string) { super(message) }
}

/** Throws an ApiError (code `bad_response`) naming the first problem, instead of letting a bad shape crash a component later. */
export function check<T>(schema: z.ZodType, what: string, data: unknown): T {
  const r = schema.safeParse(data)
  if (!r.success) {
    const i = r.error.issues[0]
    throw new ApiError(0, 'bad_response', `unexpected ${what} from the server (${i?.path.join('.') || 'root'}: ${i?.message})`)
  }
  return data as T
}

export function authHeaders(): Record<string, string> {
  const t = loadToken()
  return t ? { Authorization: `Bearer ${t}` } : {}
}

/** Turns a failed response into an ApiError carrying the server's message. A 401 on a signed-in call redirects to login. */
export async function toError(res: Response, authCall = false): Promise<ApiError> {
  let code = 'http_' + res.status
  let msg = res.statusText || 'request failed'
  try {
    const b = (await res.json()) as { error?: { code?: string; message?: string } }
    if (b.error?.message) msg = b.error.message
    if (b.error?.code) code = b.error.code
  } catch { /* not JSON */ }
  if (res.status === 401 && !authCall) { setToken(null); onUnauthorized() }
  return new ApiError(res.status, code, msg)
}

async function request<T>(method: string, path: string, body?: unknown, authCall = false): Promise<T> {
  const headers: Record<string, string> = { ...authHeaders() }
  let payload: BodyInit | undefined
  if (body instanceof FormData) payload = body
  else if (body !== undefined) { headers['Content-Type'] = 'application/json'; payload = JSON.stringify(body) }
  let res: Response
  try { res = await fetch('/api' + path, { method, headers, body: payload }) }
  catch { throw new ApiError(0, 'network', 'cannot reach the server') }
  if (!res.ok) throw await toError(res, authCall)
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

/** Reads every page of a {items, next_cursor} list. */
async function all<T>(path: string): Promise<T[]> {
  const out: T[] = []
  let cursor: string | null = null
  do {
    const sep = path.includes('?') ? '&' : '?'
    const page: { items: T[]; next_cursor: string | null } = await request('GET', `${path}${sep}limit=200${cursor ? `&cursor=${cursor}` : ''}`)
    out.push(...page.items)
    cursor = page.next_cursor
  } while (cursor)
  return out
}

const v = (version?: number) => (version ? `?version=${version}` : '')

export const api = {
  register: (email: string, password: string) => request<AuthResponse>('POST', '/auth/register', { email, password }, true),
  login: (email: string, password: string) => request<AuthResponse>('POST', '/auth/login', { email, password }, true),
  me: () => request<User>('GET', '/me'),

  projects: () => all<Project>('/projects'),
  project: (id: string) => request<Project>('GET', `/projects/${id}`),
  createProject: (name: string, description: string) => request<Project>('POST', '/projects', { name, description }),
  deleteProject: (id: string) => request<void>('DELETE', `/projects/${id}`),

  documents: (pid: string) => all<Doc>(`/projects/${pid}/documents`),
  deleteDocument: (id: string) => request<void>('DELETE', `/documents/${id}`),
  content: (docId: string) => request<DocumentContent>('GET', `/documents/${docId}/content`),
  annotations: (pid: string, version?: number) => request<Annotations>('GET', `/projects/${pid}/annotations${v(version)}`),
  addManual: (pid: string, m: ManualItem) => request<ManualItem>('POST', `/projects/${pid}/manual-items`, m),
  dismissGap: (pid: string, s: Selection) => request<void>('POST', `/projects/${pid}/possible-gaps/dismiss`, s),
  chunks: (docId: string) => all<Chunk>(`/documents/${docId}/chunks`),

  analyses: (pid: string) => all<Analysis>(`/projects/${pid}/analyses`).then((l) => l.map((a) => check<Analysis>(analysisSchema, 'analysis', a))),
  startAnalysis: (pid: string) => request<{ job_id: string; version: number }>('POST', `/projects/${pid}/analyses`),
  model: (pid: string, version?: number) => request<unknown>('GET', `/projects/${pid}/model${v(version)}`).then((m) => check<ProjectModel>(modelSchema, 'model', m)),
  diff: (pid: string, from: number, to: number) => request<ModelDiff>('GET', `/projects/${pid}/model/diff?from=${from}&to=${to}`),
  gaps: (pid: string, version?: number) => request<GapReport>('GET', `/projects/${pid}/gaps${v(version)}`),
  setOverride: (pid: string, o: Override) => request<Override>('PUT', `/projects/${pid}/overrides`, o),
  undoOverride: (pid: string) => request<HistoryEntry>('POST', `/projects/${pid}/overrides/undo`),
  overrideHistory: (pid: string) => request<HistoryEntry[]>('GET', `/projects/${pid}/overrides/history`),
  review: (pid: string, version?: number) => request<Review>('GET', `/projects/${pid}/review${v(version)}`),
  prototype: (pid: string, version?: number) => request<Prototype>('GET', `/projects/${pid}/prototype${v(version)}`),
  setGapDecision: (pid: string, gap_id: string, action: 'accept' | 'reject' | '') => request<void>('PUT', `/projects/${pid}/gap-decisions`, { gap_id, action }),
  undismissGap: (pid: string, s: Selection) => request<void>('DELETE', `/projects/${pid}/possible-gaps/dismiss`, s),
  baseline: (pid: string) => request<{ baseline: Baseline | null }>('GET', `/projects/${pid}/baseline`).then((r) => r.baseline),
  approveBaseline: (pid: string, version: number, note: string) => request<Baseline>('POST', `/projects/${pid}/baseline`, { version, note }),
  skills: () => request<Skill[]>('GET', '/skills'),
  usage: (pid: string) => request<Usage>('GET', `/projects/${pid}/usage`),
  evidence: (id: string) => request<EvidenceDetail>('GET', `/evidence/${id}`),

  ask: (pid: string, agent: string, question: string, version?: number, asRole?: string, ctx?: { lens: string; item: string }) =>
    request<{ run_id: string; version: number; agent: string }>('POST', `/projects/${pid}/agents/${agent}/ask`, { question, version: version ?? 0, as_role: asRole ?? '', lens: ctx?.lens ?? '', item: ctx?.item ?? '' }),
  agentRun: (id: string) => request<AgentRun>('GET', `/agent-runs/${id}`),
  runAll: (pid: string, version?: number) =>
    request<{ job_id: string; version: number }>('POST', `/projects/${pid}/agents/run-all`, { version: version ?? 0 }),
  artifacts: (pid: string, version?: number) => request<ArtifactInfo[]>('GET', `/projects/${pid}/artifacts${v(version)}`),
  artifact: (id: string) => request<ArtifactFull>('GET', `/artifacts/${id}`),
}

/** Uploads one file with progress (fetch cannot report upload progress, XHR can). */
export function uploadDocument(pid: string, file: File, onProgress: (pct: number) => void): Promise<Doc> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', `/api/projects/${pid}/documents`)
    const t = loadToken()
    if (t) xhr.setRequestHeader('Authorization', `Bearer ${t}`)
    xhr.upload.onprogress = (e) => { if (e.lengthComputable) onProgress(Math.round((e.loaded / e.total) * 100)) }
    xhr.onerror = () => reject(new ApiError(0, 'network', 'cannot reach the server'))
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) { resolve(JSON.parse(xhr.responseText) as Doc); return }
      if (xhr.status === 401) { setToken(null); onUnauthorized() }
      let code = 'http_' + xhr.status
      let msg = xhr.statusText || 'upload failed'
      try {
        const b = JSON.parse(xhr.responseText) as { error?: { code?: string; message?: string } }
        if (b.error?.message) msg = b.error.message
        if (b.error?.code) code = b.error.code
      } catch { /* not JSON */ }
      reject(new ApiError(xhr.status, code, msg))
    }
    const fd = new FormData()
    fd.append('file', file)
    xhr.send(fd)
  })
}
