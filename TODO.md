# TODO – pgdemo

Status of 2026-12-17. pgTestBuilder has its own TODO (`pgTestBuilder/TODO.md` on the stick).

## Open

None.

**Next release: pgdemo 1.0.7** (`build/VERSION` is 1.0.7, started 2026-12-17; 1.0.6 is
released in `releases/pgdemo/1.0.6/`). Nothing in it yet. Next: more demo schemas that each
show one PostgreSQL capability (e.g. JSON, foreign data wrappers, GIS), designed with Robert
first, as Partitioning was.

**Released: pgdemo 1.0.6** (frozen 2026-12-17, `releases/pgdemo/1.0.6/`, see
`RELEASE-1.0.6.md`). Packages built by Robert on 2026-12-17 and in the release folder with
checksums (all OK). Checked: the Linux package has no macOS file attributes; Info.plist and
FIRST_START.txt say 1.0.6 and the start text lists Partitioning; all three programs contain
the version 1.0.6 as a value of their own and the Partitioning template (with
demo_05_revenue_single_month); the README in the packages has "Partitioning demo".
Contents of 1.0.6:
- **New template "Partitioning"** (designed with Robert 2026-12-17; built 2026-12-17, see
  "Built" below; to test by Robert). The first of a series of demo schemas that each show one PostgreSQL capability
  (later e.g. JSON, foreign data wrappers, GIS), for product demos that show people why to
  use PostgreSQL. A teaching demo: each set makes one idea easy to see, not the best possible
  partitioning. NL only.
  - **Sets = one schema per set**, so the demo query never changes, only `SET search_path`
    ("no cheating"). One name entered (e.g. `part`) gives `part_plain`, `part_range`,
    `part_list`, `part_hash`, `part_sub` and the "real world" set `part_rw_range`. All sets are
    always created, with the same number of rows; "Drop existing schema" drops all six.
  - **Two tables per set, the same columns everywhere** (also in `part_plain`):
    `orders` (id, order_number, order_date, status, customer_id, customer_name, customer_city,
    sales_channel, total_amount = sum of its lines) and `order_lines` (id, order_id,
    order_date, line_no, product_group, product_code, product_name, quantity, unit_price,
    discount_pct, amount). One product level (`product_group`).
  - **Only `order_lines` is partitioned in the basic sets** (biggest table, biggest impact):
    range = RANGE on `order_date` per month 2024-2026 (36); list = LIST on `product_group`
    (5 groups each own partition + DEFAULT for the rest); hash = HASH on `order_id` (8);
    sub = RANGE per year -> HASH on `order_id` (3 x 4). The primary key of `order_lines`
    includes its partition key; FK `order_lines.order_id` -> `orders.id`; index on
    `order_lines (order_id)` in every set.
  - **Real world set `part_rw_range`:** `orders` and `order_lines` both RANGE per month; the FK
    is `(order_id, order_date)` -> `orders (id, order_date)`; shows partition-wise joins and
    dropping a month of orders and lines at once.
  - **The same data in every set** (same seed: same ids, dates, names, amounts); about 10
    orders and 50 lines per unit of size per set; Robert will go big with a custom size.
  - **In every schema:** `COMMENT ON SCHEMA` explaining the set; view `data_fingerprint` (row
    counts and an md5 of the data, to prove the sets hold the same data); view `partitions`
    (partitions with bounds and row counts); demo views `demo_01_one_order`,
    `demo_02_one_month`, `demo_03_one_group`, `demo_04_revenue_per_month`,
    `demo_05_revenue_single_month`, `demo_06_one_order_with_date`, each with a COMMENT on what
    to look for in EXPLAIN. More views maybe later. (demo_05_revenue_single_month added
    2026-12-17 on Robert's request: demo_04 for May 2024, `order_date >= '2024-05-01' AND
    order_date < '2024-06-01'` (Robert's first version with BETWEEN also read June, as it
    includes 1 June); the old demo_05 is now demo_06.)
  - Loading: COPY FREEZE per leaf partition (pgdemo routes the rows itself, also the hash
    partitions, with PostgreSQL's own hash; checked in the sandbox on PostgreSQL 16:
    identity on a partitioned table and COPY FREEZE into a partition both work).
    Command-line name `partitioning`. README: a short demo section.
  - **Built** (2026-12-17): `partitioning.go` (template, PostgreSQL's hash in Go, the leaves),
    `partitioning_test.go` (11 specs); in the engine: `Table.PartitionBy` / `Partitions` and
    `Partition` (tree with sub-partitions; every leaf has a `Fill` with exactly its rows),
    CREATE of the partitions after their table (`createStatements`, also in Preview SQL),
    `copyFreeze` now takes the rows as an iterator and `Run` loads every leaf with its own
    COPY FREEZE (and checks the leaves together have the table's row count),
    `Template.Comments` (always run) and `Template.Values` (size-dependent values in SQL, here
    the demo order), `Gen.seed`; the log shows a COMMENT as only what it comments on.
    `templates_test.go`: 20 templates, Partitioning 360,000 rows at Medium. README: section
    "Partitioning demo", row counts, tests, files; package start text lists Partitioning.
    Every value is computed from (seed, order, line), so the leaves can be loaded in any order
    with the same rows as the plain set; orders are numbered in date order (a month is a block
    of order numbers); order k has 1-9 lines (ten orders always 50); line id = order x 10 + line.
    The other templates are unchanged (the same data for the same seed).
  - **Tested in the sandbox** (2026-12-17) with the real pgx (v5.7.5) and Ginkgo (v2.23.4)
    from GitHub (the Go proxy is not reachable there) and PostgreSQL 16.15, the command line
    built without the window (no Fyne there): 91 of 91 specs pass (a wrong expectation fails);
    `pgdemo create --template partitioning` at Medium: six schemas in 4.4 s, 134 leaf
    partitions, all foreign keys and indexes made; `data_fingerprint` the same in all six sets
    (counts, totals, md5), order totals = their lines; the hash routing equal to PostgreSQL's
    for order ids 1-50,000 (modulus 8 and 4) and a few large ids; EXPLAIN of the demo views
    reads the partitions their comments say (e.g. demo_02: range 1 of 36, sub 4, others all;
    demo_01: hash 1, sub 3, range 36, rw_range 36 + 36); the README maintenance examples
    (DETACH, DROP, a Sports partition refused while the DEFAULT has Sports rows,
    partition-wise aggregate) as described; size 30,000 (10.8 million rows): 64 s on the
    2-core sandbox, list and hash generate 25-50% slower than plain (routing). Structure only
    (`--no-data --no-views`) works; Windows and macOS compile (without the window).
    Not compiled there: `ui.go`, `main.go`, `version.go` (Fyne; not changed).
    Tested by Robert 2026-12-17 on the Mac: `ginkgo -v` 91 of 91 specs passed (0.35 s).
    Tested by Robert 2026-12-17: built and run on the Mac, the schemas created on his database
    and the demo views checked in DBeaver (e.g. demo_02: range reads only order_lines_2025_03,
    cost 51 vs 1,428 in plain at Medium). Template finished (Robert, 2026-12-17).
    Optional: a big run on the PostgreSQL 18 server (e.g. size 1,000,000: 60 million rows per
    set, 360 million in all) for the timings in the presentation
    (`Presentations/Partitioning_Nibble-v0.1.pptx`, made 2026-12-17).

**Released: pgdemo 1.0.5** (frozen 2026-12-17, `releases/pgdemo/1.0.5/`, see
`RELEASE-1.0.5.md`). Packages built by Robert on 2026-12-17 (the first `build/package.sh` run
under the new module path and Go 1.26: works) and in the release folder with checksums (all
OK). Checked: the Linux package has no macOS file attributes; Info.plist and FIRST_START.txt
say 1.0.5; all three programs contain the new module path and the version 1.0.5 as a value of
their own. The source archive now also has the six `_test.go` files. Contents of 1.0.5:
- **`employee_code` in every employees table** (built 2026-12-01; Robert's request): HR,
  Nibble (and so Nibble secure, history, enterprise and their BE / DE / UK versions) and Nibble
  mini; 15 templates. An HR code in the format AAA-NNNN-A-NN (e.g. `ADY-0977-C-90`), generated
  (not derived from the employee's data), unique: `EmployeeCode(i)` in `gen.go`, an affine map
  that is a bijection on the 26^4 × 10^6 codes; column `char(13) NOT NULL UNIQUE` with a CHECK
  on the format; in Nibble after `employee_number`, in HR and Nibble mini after `id`. No local
  column name in the country versions. Computed, not drawn, so all other data stays the same
  for the same seed. Also in `his_employees` (Nibble secure history, 2026-12-02, Robert's
  choice): the same code as the current employee, after `employee_number`; `NOT NULL` with the
  format CHECK, not UNIQUE (one row per earlier version); tested in the sandbox (the code,
  number and BSN of every history row match its employee, in NL / BE / DE / UK).
- **Tests with Ginkgo** (2026-12-02; Robert wants Ginkgo in all his Go projects, starting small
  in pgdemo): `pgdemo_suite_test.go`, `generators_test.go` (EmployeeCode, BSN 11-check, IBAN NL /
  BE / DE / UK), `templates_test.go` (19 templates and their names, DDL vs values, employee_code,
  row counts at Medium, country versions, same seed same data); 26 specs, no database. Ginkgo
  v2.35.0 and Gomega v1.44.0 added by Robert with `go get`. README section "Tests".
  Checked in the sandbox against a stand-in with the same API (the real packages cannot be
  downloaded there): all 26 specs pass, and a wrong expectation is reported as a failure.
  First run by Robert: build error "Reporter already declared through dot-import of package
  ginkgo": the real Ginkgo v2 still exports a deprecated type `Reporter`. Fixed (Robert's choice,
  option 1): pgdemo's own type renamed to `RunReporter` (`db.go`, `cli.go`, `ui.go`; no change in
  behaviour); the stand-in now has that type too.
  Second run by Robert: the suite started, but timed out after 10 minutes in "never gives two
  employees the same code": Gomega's HaveKey walks all keys of the map on every call, so
  200,000 checks in a loop take minutes (the stand-in looked the key up directly). Fixed: the
  uniqueness specs fill the set and check its size once (HaveLen); the stand-in's HaveKey now
  walks the keys like the real one. The ginkgo command was not found: add $(go env GOPATH)/bin
  to PATH. The linker warning "ignoring duplicate libraries: '-lobjc'" is harmless.
  Tested by Robert 2026-12-02 on the Mac with the real Ginkgo v2.35.0 (`ginkgo -v`): 26 of 26
  specs passed in 0.127 s ("Test Suite Passed").
  Lesson for the other projects: no HaveKey (or ContainElement) on a large collection inside a
  loop; build the set and check its size, or use a plain map lookup.
  More specs (2026-12-02, Robert's choice "start 3"): `cli_test.go` (the command line with a fake
  database: arguments, exit codes, preview, .pgpass, connection, existing schema, interrupt,
  missing PostGIS), `postgis_test.go` (geometry valid and inside the municipality, address in
  building in parcel and district, GiST indexes, the PostGIS check with a fake transaction that
  embeds pgx.Tx), `mini_test.go` (foreign key values, the 80/20 split, shipment and invoice
  addresses, created_by). 80 specs in all. Checked in the sandbox against the stand-in (now with
  ContainSubstring, BeEmpty, HaveOccurred, Succeed, BeNumerically, DeferCleanup, GinkgoT):
  80 of 80 pass, wrong expectations are reported. Tested by Robert 2026-12-02 with the real
  Ginkgo (`ginkgo -v`): "Test Suite Passed" (1 suite, 3.0 s).
- **Module path and Go version** (2026-12-16; GitHub issue, as for pgTestBuilder and the other
  pgvillage-tools repos): `go.mod` `module pgdemo` -> `module github.com/pgvillage-tools/pgdemo`,
  `go 1.25.0` -> `go 1.26.0`; the one import that used the module name (`ui_about.go`:
  `internal/nibbler`) changed with it. README: "Go 1.26 or newer" and
  `go install github.com/pgvillage-tools/pgdemo@latest`. The program name stays `pgdemo`; the
  package script and fyne-cross (`GOTOOLCHAIN=auto`) are unaffected.
  Checked in the sandbox under the new module path: builds, the internal import resolves, 80 of
  80 specs pass (with Go 1.24 there: the go 1.26 line itself is checked on the Mac).
  Tested by Robert 2026-12-16 on the Mac: `ginkgo -v` 80 of 80 specs passed under the new
  module path (suite 14.6 s: the first build after the change). `bash build/package.sh`
  run by Robert at the freeze on 2026-12-17: works.
  For the other projects: a type or function in package main with the same name as a Ginkgo or
  Gomega export clashes with the dot imports (e.g. Reporter, Label, Entry, Report).
  Tested in the sandbox: all 19 templates give the same data as before apart from the new
  column (1,448 table/size comparisons); 2.5 million codes in the format and all different
  (the largest demo has 2 million employees); the column in all 15 templates, matching the
  DDL; all earlier tests; Windows and macOS compile.
  Tested by Robert 2026-12-02: the column is present and looks good; a nice column for a demo
  of Type4Type masking in pgTestBuilder (letters stay letters, digits digits, the hyphens stay,
  so the masked code still fits the format CHECK).

**Released: pgdemo 1.0.4** (frozen 2026-11-26, `releases/pgdemo/1.0.4/`, see
`RELEASE-1.0.4.md`). Packages built by Robert on 2026-11-26 and in the release folder with
checksums (all OK). Checked: the Linux package unpacks without warnings and has no macOS file
attributes; Info.plist and FIRST_START.txt say 1.0.4 and FIRST_START.txt lists Nibble mini and
PostGIS municipality; the README in the packages has both templates and "Sizes and row counts";
all three programs contain the two templates, the PostGIS check, the About window and the
version 1.0.4 as a value of their own.
**Still to check on a database (known points of 1.0.4):** Nibble mini with "Parent only" in
pgTestBuilder (the schema itself was created fine on 2026-12-02). (PostGIS municipality: created by Robert on the new PostGIS server on 2026-12-02,
worked fine.) Contents of 1.0.4:
- **README: "Sizes and row counts"** (2026-11-20): total rows per template for Small, Medium,
  Large, 100,000, 1,000,000 and 10,000,000, and the rows per unit of size; the counts depend only
  on template and size, not on the seed; country versions the same as the Dutch templates.
  Numbers generated from the template code (not typed).
- **New template "PostGIS municipality"** (built 2026-11-25, `postgis.go`; NL only; for PostGIS
  3.4, later also 3.6.2): a fictional municipality (Nibbelstad, 9 × 9 km) in RD New
  (EPSG:28992): `districts`, `streets`, `buildings`, `addresses`, `owners` (BSN), `parcels`,
  `parks`, `water`, `sensors`, `sensor_readings`, `vehicles`, `gps_tracks`; GiST indexes; views
  `district_overview`, `address_nearest_sensor`, `vehicle_kilometres`. Random but valid
  geometry inside the municipality; address in its building, building in its parcel and
  district. About 7.1 rows per unit (Medium 7,136).
  New in `db.go`: `Template.Extensions`; before anything is made, pgdemo checks that the
  extension is installed in the database (and PostGIS is 3.0 or newer), logs its version and
  schema and puts that schema on the search path of the transaction; otherwise it stops with
  what to do (CREATE EXTENSION by a superuser, or the PostGIS package on the server). Command
  line: exit code 2 for a missing extension. Preview: a note that PostGIS is needed.
  Tested in the sandbox with Go 1.24 (pgx and Fyne replaced by compile-only stand-ins, so
  `db.go` is type-checked): valid EWKT, closed simple rings, everything inside the municipality,
  the containments, foreign key values, unique parcel numbers / plates / BSN, readings in range,
  the extension check (installed, other schema, available but not installed, not on the
  server, too old), CLI exit code 2 and the preview; the other templates unchanged.
  Tested by Robert 2026-12-02: a PostGIS municipality schema created on the new PostGIS
  server, worked fine. Optional, when convenient: the three views, and once on a database
  without PostGIS (the message, exit code 2 on the command line).
- **New template "Nibble mini"** (built 2026-11-26, `nibble_mini.go`; agreed design): a smaller
  Nibble (11 tables) for testing the table class "Parent only" in pgTestBuilder (1.4.1).
  `addresses` is a customer's address book (`customer_id`) that orders (delivery address),
  shipments, invoices, employees, suppliers and warehouses also point to; 80% of the orders to
  an own address, 20% to another customer's address; shipments to the order's delivery address,
  invoices to the customer's own address. On `addresses` also `created_by` (employee id, no
  foreign key: a virtual FK on a Parent only table). About 20.8 rows per unit (Medium 20,770). NL only. Adjusted the same day on Robert's
  request: without the view `address_usage` and the tables `payments`, `regions` and
  `countries` (and so without `addresses.region_id`); 14 -> 11 tables. Later that day also
  without `addresses.previous_address_id` (the self reference).
  Tested in the sandbox: every foreign key value exists, unique columns, the share of orders to
  another customer's address (~19% at Medium), shipments and invoices to the right address,
  no foreign key on `created_by`; the other templates unchanged.
  Created by Robert 2026-12-02 on 192.168.178.142 (PostgreSQL 18.6), schema nibmini, Medium:
  11 tables, all foreign keys and indexes made, 20,770 rows (as in the README; 2,156 addresses,
  3,000 orders, 9,000 order lines, 2,250 shipments, 2,700 invoices), 1.5 s.
  Still to do: in pgTestBuilder customers driving with addresses on Follow and on Parent only.
- **About window** (built 2026-11-26; as in QNibbler and pgTestBuilder): menu Help → About pgdemo
  (macOS menu bar; a menu row on Windows and Linux). Icon, "pgdemo <version>", "Nibble-IT – demo
  schemas with generated data for PostgreSQL", the Nibbler animation
  (`internal/nibbler/nibbler.go` copied unchanged from pgTestBuilder), "Coded with love by
  Robert de Laat – www.nibble-it.nl", and in small print: the connection and server (or "Not
  connected"), the number of templates, the command line, "the connection is remembered without
  the password". New: `ui_about.go`; `ui.go` keeps the server version of the connection;
  `main.go` sets the menu. Checked in the sandbox: the animation package builds (also for
  Windows) and draws its frames; `ui_about.go` uses the same Fyne calls as pgTestBuilder's
  (both Fyne 2.8.2) but could not be compiled here (no Fyne).
  Tested by Robert 2026-11-26: builds, works and looks good.
  The source archive includes the folder `internal/` (done for 1.0.4; keep it in later freezes).

**Released: pgdemo 1.0.3** (frozen 2026-11-19, `releases/pgdemo/1.0.3/`, see
`RELEASE-1.0.3.md`). Packages built by Robert on 2026-11-19 and in the release folder with
checksums (all OK). Checked: the Linux package unpacks without warnings and has no macOS file
attributes; Info.plist and FIRST_START.txt say 1.0.3 and FIRST_START.txt mentions the command
line; the docs have the README section "Command line"; all three programs contain the command
line and the version 1.0.3 as a value of their own. Contents of 1.0.3:
- **Command line** (built 2026-11-19): `pgdemo create --template <template> --schema <name>`
  with `--size`, `--seed`, `--drop`, `--no-data`, `--no-fks`, `--no-indexes`, `--no-views`,
  `--preview` (SQL only) and the connection (`--host`, `--port`, `--database`, `--user`,
  `--sslmode`, else PGHOST etc., else the window's defaults); `pgdemo templates`, `help`,
  `version`. Password only from .pgpass (as pgTestBuilder). Exit codes 0 done, 1 failed or
  stopped (rolled back; also an existing schema without `--drop`), 2 arguments, password file or
  connection (nothing done). Output: timestamped lines on stdout; Windows writes to the command
  prompt (`start /wait` in batch files). Files: `cli.go`, `cli_pg.go`, `options.go` (the name
  checks, now shared with the window), `passfile.go` (from pgTestBuilder), `console_*.go`;
  `main.go` and `ui.go` changed; README section "Command line".
  Tested in the sandbox with Go 1.24 without pgx / Fyne (fake database): arguments, templates,
  sizes, seed, preview, .pgpass (missing, not private, no line), connection error, existing
  schema, failure, interrupt, exit codes, the shared name checks; also compiled for Windows and
  macOS. Not compiled: `ui.go` and `main.go` (need Fyne).
  Changed after Robert's finding (2026-11-19): any argument means the command line, never the
  window; options without a command or an unknown command give a message, the usage lines and
  exit code 2.
  Tested by Robert 2026-11-19 on the Mac against 192.168.178.140 (PostgreSQL 18.6): `go build`,
  `templates`, `--preview` (also without a password line), create Webshop (exit 0), the same
  again (exit 1, "use --drop"), with `--drop` (exit 0), database without a .pgpass line
  (exit 2), options without `create` (message, no window), and the window: Create with schema
  name `Demo` gives the name message.

## Parked

- **More countries** (parked 2026-11-18: not needed now, maybe in the future)
  E.g. FR, ES, SE, in the same way as BE, DE and UK (names, addresses, phone numbers, IBAN,
  plates, national ID, local column names).

- **Oracle version as a separate program** (idea, discussed 2026-11-19; may or may not be built)
  A demo schema builder for Oracle, as its own program (e.g. "orademo") with its own releases,
  not a database choice in pgdemo. Its tables and columns may differ from pgdemo's: own Oracle
  templates in Oracle style (VARCHAR2, NUMBER, JSON), no translation of the PostgreSQL DDL.
  Reuse: the data generators (names, addresses, valid national IDs, IBAN, plates, BE/DE/UK,
  seed and size) and the Fyne window; this needs the generator code in its own Go package
  (now everything is `package main`). Points of attention: driver go-ora (pure Go, no Oracle
  client; godror needs Instant Client and cgo); DDL commits at once in Oracle, so no "one
  transaction" and the program must clean up after an error; an empty string is NULL; a schema
  is a user (DBA rights to create one, or load into an existing schema); no COPY, so bulk
  inserts with array binding (slower). Start with one small template end to end. Test database:
  Oracle Database 23ai Free in Podman.
  Go structure (discussed 2026-12-02): pgdemo stays one program with `package main` in the root
  (decided by Robert). When a second program shares code with it (e.g. orademo), switch to
  `cmd/pgdemo`, `cmd/orademo` and shared packages under `internal/` (generators, templates,
  nibbler), as O2P does with its three programs.

## Releases

**Released: pgdemo 1.0.1** (frozen 2026-11-18, `releases/pgdemo/1.0.1/`, see
`RELEASE-1.0.1.md`). Packages built by Robert on 2026-11-18 and in the release folder with
checksums (all OK). Checked: the Linux package unpacks without warnings and has no macOS file
attributes; the packages say 1.0.1 (Info.plist, FIRST_START.txt).
**Known fault:** the Linux and Windows packages show "1.0.2 (dev build)" in the window title
(Linux checked by Robert 2026-11-18). fyne-cross does not pass `-ldflags "-X main.version=..."`
on to the Go build, so those programs take `build/VERSION` of the folder they were built from.
The macOS package is right (native go build). Same fault in 1.0.0 (title "dev").

**Released: pgdemo 1.0.2** (frozen 2026-11-19, `releases/pgdemo/1.0.2/`, see
`RELEASE-1.0.2.md`). Packages built by Robert on 2026-11-19 and in the release folder with
checksums (all OK). Checked: the Linux package unpacks without warnings and has no macOS file
attributes; Info.plist and FIRST_START.txt say 1.0.2 and list Nibble secure history; the
Linux and Windows programs now contain the version 1.0.2 as a value of their own (in 1.0.1
only the build/VERSION text was in them), so the version fix is in. Window title checked by
Robert 2026-11-19 on Windows (ARM VM): "PostgreSQL Demo Schema Builder 1.0.2", no "(dev build)".
Linux is built the same way (fyne-cross).
Contents of 1.0.2:
- `build/package.sh`: for the fyne-cross builds (Linux, Windows) the version is written into
  the copied `version.go` (`var version = "<version>"`) instead of relying on `-ldflags`.
  Tested on a copy of `version.go` and in the 1.0.2 packages (see above).
- **New template "Nibble secure history"** (2026-11-18, `nibble_history.go`, also BE / DE / UK):
  Nibble secure (same data for the same seed and size) plus `his_persons`, `his_customers`,
  `his_customer_contacts`, `his_employees`, `his_suppliers` with earlier versions (0-3 per row,
  `version_no`, `valid_from`, `valid_to`, `change_reason`); standalone, no foreign keys.
  Tested in the sandbox with Go 1.24 (template code only, no database): same Nibble secure data,
  history rows match the current BSN / numbers, periods without gaps, local column names.
  Tested by Robert 2026-11-18: built and run on the Mac (`go run .`), schema created on the
  server with the 5 `his_` tables, no foreign keys on them (checked in pg_constraint).
  On purpose: the versions of one row are not consistent with each other or with the current row
  (every version has its own random values); the `his_` tables are for demos, e.g. ignoring
  tables in pgTestBuilder (decided by Robert 2026-11-18).

## Done and tested

- **Release pgdemo 1.0.6** (2026-12-17): template Partitioning (six sets with the same data,
  six demo views), partitioned tables in the engine, 91 specs; sources, packages and
  checksums in `releases/pgdemo/1.0.6/`.
- **Release pgdemo 1.0.5** (2026-12-17): `employee_code`, the Ginkgo suite (80 specs), module
  path `github.com/pgvillage-tools/pgdemo` and Go 1.26; sources (with tests), packages and
  checksums in `releases/pgdemo/1.0.5/`.
- **Release pgdemo 1.0.4** (2026-11-26): templates PostGIS municipality and Nibble mini, the
  About window, README "Sizes and row counts"; sources, packages and checksums in
  `releases/pgdemo/1.0.4/`.
- **Release pgdemo 1.0.3** (2026-11-19): the command line (`pgdemo create`, `templates`, `help`,
  `version`); sources, packages and checksums in `releases/pgdemo/1.0.3/`.
- **Release pgdemo 1.0.2** (2026-11-19): template Nibble secure history (BE / DE / UK), the
  version in the Linux and Windows packages; sources, packages and checksums in
  `releases/pgdemo/1.0.2/`.
- **Release pgdemo 1.0.1** (2026-11-18): "(dev build)" title for plain builds, Linux package
  without macOS file attributes; sources, packages and checksums in `releases/pgdemo/1.0.1/`.
- **Release pgdemo 1.0.0** (2026-11-17): sources, packages and checksums in
  `releases/pgdemo/1.0.0/` (moved there 2026-11-18 from `releases/1.0.0/`, which now holds only
  pgTestBuilder 1.0.0; `RELEASE-1.0.0.md` is in both, unchanged, and still names the old paths).
- **Project folder tidied** (2026-11-18): removed `main.go.bak`, `ui.go.bak`, the old compiled
  `pgdemo` (16 Nov) and the outdated `README.pdf` (10 Nov).
