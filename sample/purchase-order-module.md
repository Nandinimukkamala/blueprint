# Purchase Order Module — Requirements (v1.2)

## 1. Overview
This document describes the Purchase Order (PO) system for a mid-size manufacturing company. The system has two modules: **Procurement** (vendors, items, purchase orders, approvals) and **Inventory** (goods receipts). All users sign in with their company email and password.

## 2. Vendors
A supplier (referred to as a vendor in the system) is a company we buy from. Each vendor has a vendor code, name, email, phone, tax registration number, payment terms in days, and a status (Active or Blocked). Blocked vendors cannot be selected on a new purchase order.

## 3. Items
Each item has an item code, description, unit of measure, standard price and category. Items are maintained by the Procurement Manager.

## 4. Purchase Orders
A purchase order has a header and one or more lines.

**Header:** PO number (generated automatically), PO date, vendor, expected delivery date, currency, status (Draft, Pending Approval, Approved, Rejected, Closed), total amount (calculated from the lines) and remarks.

**Lines:** item, quantity, unit price, tax percentage and line total (calculated). A purchase order must have at least one line.

A Requester creates a PO as a Draft, can edit it while it is a Draft, and submits it for approval.

## 5. Approval
Approval rules define amount thresholds. Each rule has a minimum amount, a maximum amount and the role that must approve. A PO up to 50,000 needs an Approver; a PO above 50,000 needs a Procurement Manager. Each approval decision must be recorded with the person who decided and the time.

## 6. Goods Receipt
When goods arrive, the Storekeeper creates a goods receipt against an approved purchase order. A goods receipt has a receipt number, receipt date, the purchase order it refers to, and one or more lines. Each line has the item, the received quantity and the accepted quantity.

## 7. Roles
- **Requester:** creates and edits draft purchase orders and submits them.
- **Approver:** approves or rejects purchase orders within the approval limit.
- **Procurement Manager:** manages vendors, items and approval rules, and approves high-value purchase orders.
- **Storekeeper:** creates goods receipts. Prices and amounts must not be visible to the Storekeeper.
- **Admin:** has full access to everything.

## 8. Screens
- **Dashboard:** KPI cards for open purchase orders, pending approvals and spend this month; a bar chart of spend by vendor; a table of the most recent purchase orders.
- **Purchase Order List:** filter by status, vendor and date range.
- **Purchase Order Form:** a header section (PO number, date, vendor, delivery date, currency, remarks) and a lines grid where rows can be added or removed, with the total shown below. Buttons: Save Draft and Submit for Approval.
- **Goods Receipt Form:** choose an approved PO, then enter received and accepted quantities per line.
- **Vendor Master:** list and form for vendors.
- **Item Master:** list and form for items.
