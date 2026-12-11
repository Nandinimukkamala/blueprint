---
name: procurement-erp-domain
description: Domain knowledge for procure-to-pay documents (vendors, items, purchase orders, approvals, goods receipts, invoices). Load when a project describes purchasing or inventory.
agents: [analyst, backend, security]
---

# Procure-to-pay domain notes

Typical flow: requisition -> purchase order (PO) -> approval -> goods receipt (GRN) -> vendor invoice -> payment.

Common entities and synonyms: Vendor = Supplier; Item = Material = Product; PO header + PO lines; GRN = Goods Receipt Note = Receipt; Approval rule/matrix = authority limits by amount.

Things documents often leave implicit (mark as `assumed` if you add them): approval history/log, audit fields (created by/at), status transition rules, document numbering sequences, three-way match (PO, receipt, invoice).

Typical permission patterns: requester creates; approver approves within limit; storekeeper receives goods and should not see prices; finance sees invoices. Segregation of duties: the creator of a PO should not approve the same PO.
