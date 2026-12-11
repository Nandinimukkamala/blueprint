import type { ProjectModel } from '../api/types'
import { modelMarkdown, openApiSkeleton, zipFiles, type Endpoint } from './exports'

export interface ExportJob { name: string; slug: string; model: ProjectModel; ddl?: string; endpoints?: Endpoint[]; zip: boolean; baseline?: string }
export type ExportResult = { files: Record<string, string>; zip?: Uint8Array }

/** The CPU-heavy part of an export (Markdown, OpenAPI JSON, zip). Pure, so it runs in a Web Worker or inline. */
export function buildExport(j: ExportJob): ExportResult {
  const files: Record<string, string> = { [`${j.slug}-model.md`]: modelMarkdown(j.name, j.model, j.baseline) }
  if (j.ddl !== undefined) files[`${j.slug}-schema.sql`] = j.ddl
  if (j.endpoints) files[`${j.slug}-openapi.json`] = JSON.stringify({ ...openApiSkeleton(j.name, j.endpoints), ...(j.baseline ? { 'x-baseline': j.baseline } : {}) }, null, 2)
  return { files, zip: j.zip ? zipFiles(files) : undefined }
}
