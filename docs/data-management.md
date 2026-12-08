# Data management

## Student import

The import picker accepts `.csv` and `.xlsx`. It reads the first worksheet
in an XLSX workbook. Files are limited to 20 MiB and 10,000 student rows.

The first row must contain a name column. Accepted headers are:

| Field | Accepted column names |
|---|---|
| Required name | `Nama`, `Nama Peserta`, `Full Name`, `Full_Name` |
| NISN | `NISN` |
| Participant number | `No Peserta`, `Nomor Peserta`, `Participant Number` |
| Class | `Kelas`, `Class Name` |

Header matching ignores case, spaces, punctuation, and an initial UTF-8
BOM. Unknown columns are ignored. NISN and participant number stay text
so leading zeroes are preserved. The importer rejects duplicate nonempty
NISN or participant numbers, both against existing students and within
the file. It inserts the whole file in one transaction; a bad row leaves
the database unchanged.

The header requirements, 20 MiB limit, 10,000 row limit, and exact column
aliases are implementation defaults for this release. They can be revised
when the user's source files are available.

## Answer key model

Each save creates a new immutable answer key version. Section A uses one
choice A–E, Section B uses one or more A–E choices, and Section C stores a
category label per statement. The expected number of items is optional.
The record reports whether the configured count matches the entered count.
It does not claim complete template coverage until the template question
map is defined in the template phase.

## Local database

Migrations are embedded in the executable and run transactionally on
startup. SQLite foreign key enforcement is enabled. Scan history prevents
deleting an exam that already has scan sessions.
