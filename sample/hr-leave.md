# HR Leave Management — Requirements (v0.4)

## 1. Overview
This document describes the leave system for a 300-person services company. The system has two modules: **Leave** (leave types, balances and leave requests) and **People** (employees and departments). Everyone signs in with their company email and password.

## 2. Employees
An employee has an employee number, full name, work email, department, job title, a manager, a hire date and a status (Active or Terminated). An employee's salary and national ID number are held in the HR record but are not part of this module.

## 3. Departments
A department has a name and a head of department, who is an employee.

## 4. Leave types
Each leave type has a name (for example Annual, Sick, Unpaid), a yearly allowance in days and a flag saying whether it needs a medical certificate.

## 5. Leave balances
Every employee has a leave balance per leave type and year, with days entitled, days taken and days remaining (calculated).

## 6. Leave requests
An employee submits a leave request with a leave type, start date, end date, number of days (calculated), a reason and a status (Draft, Submitted, Approved, Rejected, Cancelled). A request cannot be approved if it exceeds the remaining balance. The employee's manager approves or rejects the request, and each decision is recorded with the decider, the time and a comment. Employees can cancel their own request until it starts.

## 7. Roles
- **Employee:** submits and cancels their own leave requests and sees their own balances.
- **Manager:** approves or rejects requests from their direct reports and sees their team's calendar.
- **HR Officer:** manages leave types, adjusts balances and sees all requests. HR Officers must not see an employee's reason for sick leave.
- **Admin:** has full access to everything.

## 8. Screens
- **My Leave:** the employee's balances and a list of their requests.
- **Leave Request Form:** choose type and dates, enter a reason, Save Draft or Submit.
- **Approval Inbox:** the manager's list of pending requests with Approve and Reject buttons.
- **Team Calendar:** a month view of who is away.
- **Leave Type Admin:** list and form for leave types.
- **Balance Adjustment:** the HR Officer's page for correcting a balance.

## 9. Open points
Public holidays and how half-day leave is counted have not been decided. Carry-over of unused days into the next year is still to be agreed.
