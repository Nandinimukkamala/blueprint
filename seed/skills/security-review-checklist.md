---
name: security-review-checklist
description: Checklist for reviewing a documented application design for access-control and data-protection gaps. Load for any security review or finding explanation.
agents: [security]
---

# Design security review checklist

Review the documented design only; do not claim code vulnerabilities.

1. Authentication: how users sign in, password rules, session timeout, lockout, MFA. Missing = documentation gap.
2. Authorization: every screen and entity has an owner role; no "everyone can edit"; admin scope is explicit.
3. Segregation of duties: create vs approve vs pay should not sit with one role.
4. Sensitive data: personal contact data, tax and bank identifiers, salaries, prices visible to roles that do not need them; masking and export rules.
5. Auditability: who changed what and when for transactional records; approval decisions recorded with person and time.
6. Integrations and exports: file uploads, CSV/Excel exports, APIs without stated access rules.
7. Explicit restrictions in the text ("must not be visible to...") must appear in the permissions; flag any that do not.

Finding style: one issue per finding, severity (high, medium, low, info), the affected model element, one-sentence recommendation. Cite evidence when the document states the requirement.
