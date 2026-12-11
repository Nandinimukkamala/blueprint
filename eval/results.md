# Evaluation results

Model: `gemini-3.5-flash-lite` · run on 2026-12-07 06:20 UTC · 5 sample(s) · 3 run(s) each, fresh model calls (LLM cache bypassed)

Every cell is the mean over the runs with the min to max range in brackets. Scores compare the extracted model with the hand-labeled `sample/*.expected.json` files. Matching: entities by normalized name or alias; fields by key field name (one may extend the other); relationships as unordered entity pairs; roles by name; screens by name or containment; permissions by role, action and subject; restrictions by role, entity and field. Field precision counts every field of a matched entity but only key fields are labeled, so it is a lower bound. Totals pool the counts of all samples within a run.

| Total | entities | fields | relationships | roles | screens | permissions | restrictions |
|---|---|---|---|---|---|---|---|
| Precision | 0.97 (0.97-0.97) | 0.87 (0.84-0.92) | 0.99 (0.96-1.00) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 0.60 (0.53-0.64) | 0.69 (0.33-1.00) |
| Recall | 0.93 (0.93-0.93) | 0.89 (0.88-0.90) | 0.82 (0.75-0.93) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 0.64 (0.58-0.67) | 1.00 (1.00-1.00) |
| F1 | 0.95 (0.95-0.95) | 0.88 (0.86-0.91) | 0.89 (0.86-0.96) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 0.61 (0.59-0.64) | 0.79 (0.50-1.00) |

F1 per sample:

| Sample | entities | fields | relationships | roles | screens | permissions | restrictions |
|---|---|---|---|---|---|---|---|
| clinic-appointments | 0.89 (0.89-0.89) | 0.89 (0.87-0.92) | 0.86 (0.86-0.86) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 0.00 (0.00-0.00) | 0.00 (0.00-0.00) |
| hr-leave | 0.91 (0.91-0.91) | 0.79 (0.74-0.85) | 0.75 (0.50-0.91) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 0.76 (0.71-0.86) | 1.00 (1.00-1.00) |
| inventory | 1.00 (1.00-1.00) | 0.83 (0.76-0.89) | 0.77 (0.50-1.00) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 0.40 (0.36-0.44) | 0.73 (0.40-1.00) |
| library-lending | 1.00 (1.00-1.00) | 0.96 (0.96-0.96) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 0.00 (0.00-0.00) | 0.00 (0.00-0.00) |
| purchase-order-module | 0.93 (0.93-0.93) | 0.91 (0.91-0.91) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 1.00 (1.00-1.00) | 0.00 (0.00-0.00) | 0.00 (0.00-0.00) |

| Total | Invented items % | Quote failures % | Assumed % | Tokens in | Tokens out |
|---|---|---|---|---|---|
| mean (min-max) | 1 (1-1) | 2 (1-4) | 6 (4-7) | 10489 (9954-10762) | 22717 (21247-23920) |

Invented = produced entities, roles and screens that match no label or optional entity. Quote failures = items whose quote could not be verified against the document (downgraded or dropped), over all items. Assumed = items marked assumed, over all items.

**clinic-appointments** missed entities in at least one run: DoctorSchedule

**hr-leave** missed entities in at least one run: ApprovalDecision
