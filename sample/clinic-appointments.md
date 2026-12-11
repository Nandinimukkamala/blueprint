# Clinic Appointment Booking — Requirements (v0.9)

## 1. Overview
This document describes the appointment system for a small outpatient clinic. The system has two modules: **Scheduling** (doctors, working hours and appointments) and **Records** (patients and visit notes). Everyone signs in with an email address and password.

## 2. Patients
A patient is a person who visits the clinic. Each patient has a patient number, full name, date of birth, phone, email and an address. A patient's phone number must be unique.

## 3. Doctors
A doctor works at the clinic. Each doctor has a staff number, full name, specialty and a status (Active or On Leave). A doctor has a weekly schedule: for each working day, a start time and an end time.

## 4. Appointments
An appointment books one patient with one doctor for a 30-minute time slot. Each appointment has a date, a start time, a reason for the visit and a status (Booked, Checked In, Completed, Cancelled or No Show). Two appointments for the same doctor cannot overlap. A patient can cancel an appointment up to 2 hours before it starts.

## 5. Visit notes
After an appointment the doctor writes a visit note. A visit note belongs to one appointment and has a diagnosis, treatment notes, a follow-up date and the time it was written. Only the doctor who saw the patient and the Admin can read visit notes. Receptionists must not see visit notes.

## 6. Roles
- **Patient:** books and cancels their own appointments.
- **Receptionist:** books, moves and cancels appointments for any patient, and checks patients in.
- **Doctor:** sees their own appointments and writes visit notes.
- **Admin:** has full access to everything.

## 7. Screens
- **Dashboard:** KPI cards for today's appointments, checked-in patients and no-shows this week.
- **Appointment Calendar:** a day view per doctor showing booked slots.
- **Appointment Form:** pick a patient, doctor, date and slot, and enter the reason for the visit.
- **Patient Form:** create and edit a patient.
- **Doctor Schedule:** edit a doctor's weekly working hours.
- **Visit Note Form:** the doctor's page for writing a visit note for one appointment.
