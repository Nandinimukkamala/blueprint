// Response shapes of the Go API. User, Project, Doc and Chunk come from the generated schema.ts (npm run types);
// the rest are described loosely in openapi.yaml, so they stay hand-written until the spec covers them.
import type { components } from './schema'

export type User = components['schemas']['User']
export interface AuthResponse { token: string; user: User }
export type Project = components['schemas']['Project']
export type Doc = components['schemas']['Document']
export type Chunk = components['schemas']['Chunk']
export type AnnotationSpan = components['schemas']['AnnotationSpan']
export type Annotations = components['schemas']['Annotations']
export type DocumentContent = components['schemas']['DocumentContent']
export type ManualItem = components['schemas']['ManualItem']
export type Selection = components['schemas']['Selection']

export interface Summary {
  counts: Record<string, number>
  assumed: Record<string, number>
  warnings: string[]
  batches: number
  failed_batches: number
  tokens: { input: number; output: number; llm_calls: number; cache_hits: number; retries?: number; rate_limited?: number; timeouts?: number; throttled?: number }
  reused_batches?: number
  trace?: Trace
}
export interface Span { id: number; parent: number; name: string; start_ms: number; ms: number; attrs?: Record<string, string | number | boolean> }
export interface Trace { id: string; spans: Span[] }
export interface Analysis {
  version: number; status: 'queued' | 'running' | 'done' | 'failed' | string
  summary: Summary | null; error?: string; created_at: string
}

export type Status = 'stated' | 'assumed'
export interface Evidence { id: string; chunk_id: string; quote: string }
export interface Field {
  id: string; name: string; type: string; required: boolean; enum_values: string[] | null
  status: Status; assumption_reason: string
}
export interface Entity {
  id: string; name: string; aliases: string[] | null; description: string; module: string
  status: Status; assumption_reason: string; fields: Field[] | null; evidence: Evidence[] | null
}
export interface Module { id: string; name: string; description: string; status: Status; evidence: Evidence[] | null }
export interface Relationship {
  id: string; from: string; to: string; cardinality: string; label: string
  status: Status; assumption_reason: string
}
export interface Role { id: string; name: string; description: string; status: Status }
export interface ScreenField { label: string; entity_field: string; widget: string; required: boolean }
export interface Screen {
  id: string; name: string; kind: string; description: string; module: string; entity: string
  status: Status; fields: ScreenField[] | null; evidence: Evidence[] | null
}
export interface Permission {
  id: string; subject_id: string; evidence: Evidence[] | null; role: string
  subject_type: string; subject: string; action: string
}
export interface FieldRestriction {
  id: string; role: string; entity: string; field: string; restriction: 'hidden' | 'readonly'
  status: Status; assumption_reason: string | null; evidence: Evidence[] | null
}
export interface ProjectModel {
  modules: Module[] | null; entities: Entity[] | null; relationships: Relationship[] | null
  roles: Role[] | null; screens: Screen[] | null; permissions: Permission[] | null
  field_restrictions?: FieldRestriction[] | null
}

export interface EvidenceDetail {
  id: string; quote: string; document: string; document_id: string; chunk_id: string
  heading_path: string; page: number | null; chunk_text: string
  quote_start: number; quote_end: number // rune offsets into chunk_text, -1 when not found
}

export interface Citation { type: 'entity' | 'field' | 'screen' | 'role' | 'evidence' | 'artifact'; id: string }
export interface Attachment { kind: 'ui_spec' | 'table' | 'diagram' | 'stat'; ref: string; label?: string; value?: number }
export interface Answer {
  answer_markdown: string; citations: Citation[] | null; assumptions: string[] | null; partial?: boolean
  attachments?: Attachment[] | null; choices?: string[]
}
export interface AgentRun {
  id: string; job_id: string; agent: string; question: string; version: number
  status: 'queued' | 'running' | 'done' | 'failed' | string
  answer: Answer | null; error?: string; tokens_in: number; tokens_out: number
  created_at: string; finished_at: string | null; skills_loaded?: string[]
}

export interface Skill { name: string; description: string; agents: string[] }

export interface ArtifactInfo {
  id: string; agent: string; kind: string; name: string; version: number; created_at: string
}
export interface ArtifactFull extends ArtifactInfo { content: unknown }

export interface JobEvent { id: number; type: string; data: unknown }

export const AGENTS = ['backend', 'frontend', 'architecture', 'security'] as const
export type AgentName = (typeof AGENTS)[number]

export type ChangeKind = 'added' | 'removed' | 'changed'
export interface Change {
  kind: ChangeKind; name: string; parent?: string; details?: string[]; status?: string; evidence: Evidence[] | null
}
export interface ModelDiff {
  entities: Change[] | null; fields: Change[] | null; relationships: Change[] | null
  roles: Change[] | null; screens: Change[] | null; permissions: Change[] | null; field_restrictions?: Change[] | null
}

export interface Usage { tokens_today: number; budget: number }

export type OverrideType = 'module' | 'entity' | 'field' | 'relationship' | 'role' | 'screen' | 'permission' | 'field_restriction'
export interface Override { subject_type: OverrideType; name: string; action: 'confirm' | 'edit' | 'reject'; new_value: string }
export interface Gap {
  id: string; severity: 'high' | 'medium' | 'low'; rule: string; module: string; subject_type: string; subject: string
  message: string; hint: string; quote: string; evidence_id: string
}
export interface ModuleScore { module: string; items: number; flagged: number; score: number }
export interface GapReport { gaps: Gap[]; modules: ModuleScore[] }
export interface HistoryEntry {
  id: number; subject_type: OverrideType; name: string
  prev_action: Override['action'] | null; prev_value: string; action: Override['action'] | null; new_value: string
  undone: boolean; created_at: string
}

export interface ReviewItem {
  key: string; kind: 'assumed' | 'gap'; subject_type: string; name: string; label: string; reason: string; module: string
  severity?: string; quote?: string; evidence_id?: string; editable: '' | 'text' | 'field_type' | 'cardinality'; new: boolean
}
export interface ReviewProgress { module: string; total: number; reviewed: number }
export interface ReviewSentence { document_id: string; chunk_id: string; start: number; end: number; text: string }
export interface Baseline { version: number; approved_by: string; approved_at: string; note: string }
export interface Review {
  items: ReviewItem[]; overall: ReviewProgress; modules: ReviewProgress[]; version: number
  sentences: ReviewSentence[]; baseline: Baseline | null
}

/** What one finished batch found while an analysis runs (pre-merge, never used for answers). */
export interface PartialItem {
  type: 'entity' | 'role' | 'screen' | 'relationship'; name: string; from?: string; to?: string; status: string
  spans: { chunk_id: string; start: number; end: number }[] | null
}
export interface LiveModel { lastId: number; done: number; total: number; items: PartialItem[] }

export interface ProtoEvidence { id: string; chunk_id: string; quote: string }
export interface ProtoTransition { entity: string; field: string; from: string; to: string; action: string; role: string; status: string; assumption_reason: string; evidence: ProtoEvidence[] | null }
export interface ProtoStep {
  action: string; entity: string; screen: string; from: string; to: string; role: string; assumed: boolean
  roles: Record<string, { allowed: boolean; reason?: string; evidence?: ProtoEvidence }>
}
export interface Prototype {
  note: string
  machines: { entity: string; field: string; states: string[]; transitions: ProtoTransition[] }[]
  links: { screen: string; action: string; target: string; basis: string }[]
  samples: Record<string, Record<string, string>>
  hidden: Record<string, Record<string, string[]>>
  scenarios: { name: string; entity: string; steps: ProtoStep[] }[]
  markdown: string
}
