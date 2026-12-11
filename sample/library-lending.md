# Library Lending System — Requirements (v1.0)

## 1. Overview
This document describes the lending system for a public library. The system has two modules: **Catalog** (books and their physical copies) and **Circulation** (members, loans, reservations and fines). Staff sign in with their library email and password.

## 2. Books and copies
A book is a title in the catalog. Each book has an ISBN, title, author, publisher, publication year and a category. The library owns one or more physical copies of a book. Each copy has a barcode, a shelf location and a status (Available, On Loan, Lost or Damaged). A copy belongs to exactly one book.

## 3. Members
A member is a person registered with the library. Each member has a membership number, full name, email, phone, date joined and a status (Active or Suspended). Suspended members cannot borrow books.

## 4. Loans
A loan records that one member borrowed one copy. Each loan has a loan date, a due date, a return date (empty until the copy is returned) and a status (Open, Returned or Overdue). The due date is 21 days after the loan date. A member can have at most 5 open loans.

## 5. Reservations
When every copy of a book is on loan, a member can reserve the book. A reservation has the member, the book, the reservation date and a status (Waiting, Ready or Cancelled). When a copy is returned, the oldest waiting reservation becomes Ready.

## 6. Fines
When a copy is returned after its due date, the system creates a fine for the loan. A fine has an amount (0.50 per day late), the loan it belongs to, a status (Unpaid or Paid) and the date it was paid.

## 7. Roles
- **Librarian:** registers members, creates loans, records returns and takes fine payments.
- **Cataloger:** adds and edits books and copies. A Cataloger cannot see member details or fines.
- **Member:** can search the catalog, see their own loans and place reservations.
- **Admin:** has full access to everything.

## 8. Screens
- **Dashboard:** KPI cards for open loans, overdue loans and unpaid fines; a table of the most recent loans.
- **Catalog Search:** search books by title, author or category; shows how many copies are available.
- **Book Form:** a book header and a grid of its copies where copies can be added or removed.
- **Member Form:** create and edit a member.
- **Loan Desk:** scan a member card and a copy barcode to create a loan, and scan a copy to return it.
- **Overdue Report:** a table of overdue loans with the member and the days late.
