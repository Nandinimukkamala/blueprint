import { z } from 'zod'

// Runtime checks for the responses the UI cannot work without. They check the shape the UI reads
// (ids, names, status, list-or-null) and let extra fields through, so a new backend field never breaks the page.
const list = <T extends z.ZodType>(t: T) => z.array(t).nullable()
const item = z.looseObject({ id: z.string(), status: z.string() })
const named = z.looseObject({ id: z.string(), name: z.string(), status: z.string() })

export const modelSchema = z.looseObject({
  modules: list(named), entities: list(z.looseObject({ id: z.string(), name: z.string(), status: z.string(), fields: list(item) })),
  relationships: list(z.looseObject({ id: z.string(), from: z.string(), to: z.string() })),
  roles: list(named), screens: list(named), permissions: list(z.looseObject({ id: z.string(), role: z.string() })),
})

export const analysisSchema = z.looseObject({ version: z.number(), status: z.string(), created_at: z.string() })
