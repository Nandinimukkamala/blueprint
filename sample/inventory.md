# Warehouse Inventory — Requirements (v0.6)

## 1. Overview
This document describes the stock system for one distribution warehouse. The system has two modules: **Catalog** (products, categories and suppliers) and **Stock** (locations, stock levels and stock movements). All users sign in with a username and password.

## 2. Products
A product has a SKU, name, description, category, unit of measure, unit cost, reorder level and a status (Active or Discontinued). Each product comes from one supplier.

## 3. Categories and suppliers
A category has a name. A supplier has a name, contact email, phone and lead time in days.

## 4. Locations
A location is a bin in the warehouse, with a code, an aisle, a shelf and a capacity.

## 5. Stock levels
The stock level records the quantity on hand of one product in one location.

## 6. Stock movements
Every change in stock is a stock movement with a movement number, date, product, location, quantity, type (Receipt, Issue, Transfer or Adjustment), the person who made it and a note. Stock cannot go below zero. A movement can never be edited or deleted after it is saved; mistakes are corrected with an adjustment.

## 7. Roles
- **Picker:** records issues and transfers and sees stock levels.
- **Receiver:** records receipts from suppliers.
- **Inventory Controller:** records adjustments, manages products and locations, and sees unit costs and stock values. Pickers and Receivers must not see unit cost or stock value.
- **Admin:** has full access to everything.

## 8. Screens
- **Stock Dashboard:** KPI cards for items below reorder level and movements today, and a bar chart of stock by category.
- **Product List:** search and filter by category and status.
- **Product Form:** create and edit a product.
- **Stock Movement Form:** record a receipt, issue or transfer.
- **Low Stock Report:** products at or below their reorder level.
- **Location Form:** create and edit a location.

## 9. Open points
Whether stock is counted in batches or lots has not been decided. The cycle-count process is not yet defined.
