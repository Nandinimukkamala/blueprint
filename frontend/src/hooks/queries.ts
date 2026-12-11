import { useQuery } from '@tanstack/react-query'
import { api } from '../api/client'

// Query keys always carry the project id (and version where the data depends on it).
export const keys = {
  projects: ['projects'] as const,
  project: (id: string) => ['project', id] as const,
  documents: (pid: string) => ['documents', pid] as const,
  chunks: (docId: string) => ['chunks', docId] as const,
  analyses: (pid: string) => ['analyses', pid] as const,
  model: (pid: string, version: number) => ['model', pid, version] as const,
  artifacts: (pid: string, version: number) => ['artifacts', pid, version] as const,
  artifact: (id: string) => ['artifact', id] as const,
  evidence: (id: string) => ['evidence', id] as const,
}

export const useProjects = () => useQuery({ queryKey: keys.projects, queryFn: api.projects })
export const useProject = (id: string) => useQuery({ queryKey: keys.project(id), queryFn: () => api.project(id) })
export const useDocuments = (pid: string) => useQuery({ queryKey: keys.documents(pid), queryFn: () => api.documents(pid) })
export const useChunks = (docId: string | null) =>
  useQuery({ queryKey: keys.chunks(docId ?? ''), queryFn: () => api.chunks(docId!), enabled: !!docId })
export const useAnalyses = (pid: string) => useQuery({ queryKey: keys.analyses(pid), queryFn: () => api.analyses(pid) })
// version 0 = latest finished version
export const useModel = (pid: string, version: number, enabled = true) =>
  useQuery({ queryKey: keys.model(pid, version), queryFn: () => api.model(pid, version || undefined), enabled })
export const useArtifacts = (pid: string, version: number, enabled = true) =>
  useQuery({ queryKey: keys.artifacts(pid, version), queryFn: () => api.artifacts(pid, version || undefined), enabled })
export const useArtifact = (id: string | null) =>
  useQuery({ queryKey: keys.artifact(id ?? ''), queryFn: () => api.artifact(id!), enabled: !!id })
export const useEvidence = (id: string | null) =>
  useQuery({ queryKey: keys.evidence(id ?? ''), queryFn: () => api.evidence(id!), enabled: !!id })
export const useDiff = (pid: string, from: number, to: number, enabled: boolean) =>
  useQuery({ queryKey: ['diff', pid, from, to] as const, queryFn: () => api.diff(pid, from, to), enabled })
export const useUsage = (pid: string) => useQuery({ queryKey: ['usage', pid] as const, queryFn: () => api.usage(pid) })
export const useGaps = (pid: string, version: number, enabled = true) =>
  useQuery({ queryKey: ['gaps', pid, version] as const, queryFn: () => api.gaps(pid, version || undefined), enabled })
export const useDocContent = (docId: string | null) =>
  useQuery({ queryKey: ['content', docId ?? ''] as const, queryFn: () => api.content(docId!), enabled: !!docId })
export const useAnnotations = (pid: string, version: number, enabled = true) =>
  useQuery({ queryKey: ['annotations', pid, version] as const, queryFn: () => api.annotations(pid, version || undefined), enabled })
export const useReview = (pid: string, version: number, enabled = true) =>
  useQuery({ queryKey: ['review', pid, version] as const, queryFn: () => api.review(pid, version || undefined), enabled })
export const useBaseline = (pid: string) => useQuery({ queryKey: ['baseline', pid] as const, queryFn: () => api.baseline(pid) })
export const usePrototype = (pid: string, version: number, enabled = true) =>
  useQuery({ queryKey: ['prototype', pid, version] as const, queryFn: () => api.prototype(pid, version || undefined), enabled })
