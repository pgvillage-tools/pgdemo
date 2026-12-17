package main

import (
	"fmt"
	"strings"
)

// Table describes one demo table: its DDL and how to generate its rows.
// "{s}" in any SQL string is replaced by the quoted schema name, "{s_hr}" by
// the quoted name of the extra schema with suffix "hr" (see Template.Schemas).
type Table struct {
	Name    string
	Schema  string   // "" = the main schema, otherwise the suffix of an extra schema
	DDL     string   // column definitions (inside CREATE TABLE ( ... ))
	HasID   bool     // has an identity column "id" whose sequence must be reset after loading
	FKs     []string // ALTER TABLE ... ADD CONSTRAINT ... statements
	Indexes []string
	Cols    []string                  // column order used by Row
	Rows    func(n int) int           // number of rows for base size n
	Row     func(g *Gen, k int) []any // values for row k (1-based)

	// Partitioned table: PartitionBy is the PARTITION BY clause, e.g.
	// "RANGE (order_date)"; Partitions are created after the table, and the
	// data is loaded into every leaf partition directly (COPY FREEZE is not
	// allowed on the partitioned table itself), with the rows of its Fill.
	PartitionBy string
	Partitions  []Partition
}

// Partition is one partition of a partitioned table. With PartitionBy and Subs
// it is partitioned itself (sub-partitioning); otherwise it is a leaf and Fill
// gives exactly its rows (the rows of all leaves together are Rows(n)).
type Partition struct {
	Name        string // table name of the partition, in the schema of its table
	Bound       string // FOR VALUES ... or DEFAULT
	PartitionBy string
	Subs        []Partition
	Fill        func(g *Gen, n int, yield func(row []any) bool)
}

// Leaves returns the leaf partitions in creation order.
func (t Table) Leaves() []Partition {
	var out []Partition
	var walk func(ps []Partition)
	walk = func(ps []Partition) {
		for _, p := range ps {
			if len(p.Subs) > 0 {
				walk(p.Subs)
			} else {
				out = append(out, p)
			}
		}
	}
	walk(t.Partitions)
	return out
}

type Template struct {
	Name        string
	Description string
	Schemas     []string // suffixes of extra schemas: "hr" makes <name>_hr next to <name>
	MainSuffix  string   // when set, the main schema is <name>_<MainSuffix> instead of <name>
	Tables      []Table  // in creation / load order (parents first)
	Views       []string
	Locale      string   // country of the personal values ("" = NL), see locale.go
	Renames     []Rename // column renames at the end (local column names)
	Extensions  []string // extensions the database must have, e.g. "postgis" (checked before anything is made)
	Comments    []string // COMMENT ON ... statements, always run (also without the example views)

	// Values gives size-dependent values for the SQL of the template, e.g. an
	// order id that exists at every size: "{name}" is replaced by its value.
	Values func(n int) map[string]string
}

// schemaRef is the placeholder for a table's schema: {s} or {s_<suffix>}.
func schemaRef(suffix string) string {
	if suffix == "" {
		return "{s}"
	}
	return "{s_" + suffix + "}"
}

// fks builds a foreign key between tables that may be in different schemas.
func fks(schema, table, name, cols, refSchema, ref, refCols, extra string) string {
	s := fmt.Sprintf("ALTER TABLE %s.%s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s.%s (%s)",
		schemaRef(schema), table, name, cols, schemaRef(refSchema), ref, refCols)
	if extra != "" {
		s += " " + extra
	}
	return s
}

// idxs creates an index on a table in schema (suffix).
func idxs(schema, table string, cols ...string) string {
	return fmt.Sprintf("CREATE INDEX ON %s.%s (%s)", schemaRef(schema), table, strings.Join(cols, ", "))
}

// uidxs creates a unique index on a table in schema (suffix).
func uidxs(schema, table string, cols ...string) string {
	return fmt.Sprintf("CREATE UNIQUE INDEX ON %s.%s (%s)", schemaRef(schema), table, strings.Join(cols, ", "))
}

var Templates = func() []*Template {
	ts := []*Template{webshop(), hr(), library(), school(), nibble(), nibbleMini(), nibbleSecure(), nibbleSecureHistory(), nibbleEnterprise(), postgisMunicipality(), partitioning()}
	for _, mk := range []func() *Template{nibbleSecure, nibbleSecureHistory, nibbleEnterprise} {
		for _, loc := range templateLocales {
			ts = append(ts, localized(mk(), loc))
		}
	}
	return ts
}()

func TemplateNames() []string {
	names := make([]string, len(Templates))
	for i, t := range Templates {
		names[i] = t.Name
	}
	return names
}

func TemplateByName(name string) *Template {
	for _, t := range Templates {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// EstimateRows returns a human readable row overview for base size n.
func EstimateRows(t *Template, n int) string {
	parts := make([]string, 0, len(t.Tables))
	total := 0
	for _, tb := range t.Tables {
		c := tb.Rows(n)
		total += c
		name := tb.Name
		if tb.Schema != "" {
			name = tb.Schema + "." + tb.Name
		}
		parts = append(parts, fmt.Sprintf("%s: %d", name, c))
	}
	return strings.Join(parts, " · ") + fmt.Sprintf("\nTotal: %d rows", total)
}

func fk(table, col, ref string) string {
	return fmt.Sprintf("ALTER TABLE {s}.%s ADD CONSTRAINT %s_%s_fk FOREIGN KEY (%s) REFERENCES {s}.%s (id)",
		table, table, col, col, ref)
}

func idx(table string, cols ...string) string {
	return fmt.Sprintf("CREATE INDEX ON {s}.%s (%s)", table, strings.Join(cols, ", "))
}

const idCol = "id integer GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY"

// ---------------------------------------------------------------- Webshop

func webshop() *Template {
	nCat := func(n int) int { return len(categoryNames) }
	nProd := func(n int) int { return max(20, n/2) }
	nCust := func(n int) int { return max(10, n) }
	nOrd := func(n int) int { return nCust(n) * 3 }
	nItem := func(n int) int { return nOrd(n) * 3 }

	return &Template{
		Name:        "Webshop",
		Description: "Customers, categories, products, orders and order lines.",
		Tables: []Table{
			{
				Name: "categories", HasID: true,
				DDL: idCol + `,
    name        text NOT NULL UNIQUE,
    description text`,
				Cols: []string{"id", "name", "description"},
				Rows: nCat,
				Row: func(g *Gen, k int) []any {
					name := categoryNames[k-1]
					return []any{k, name, "All kinds of " + strings.ToLower(name)}
				},
			},
			{
				Name: "products", HasID: true,
				DDL: idCol + `,
    category_id integer NOT NULL,
    name        text NOT NULL,
    price       numeric(10,2) NOT NULL CHECK (price >= 0),
    stock       integer NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now()`,
				FKs:     []string{fk("products", "category_id", "categories")},
				Indexes: []string{idx("products", "category_id")},
				Cols:    []string{"id", "category_id", "name", "price", "stock", "created_at"},
				Rows:    nProd,
				Row: func(g *Gen, k int) []any {
					price := g.Money(2, 750)
					g.prices = append(g.prices, price)
					name := fmt.Sprintf("%s %s %d", g.Pick(productAdjectives), g.Pick(productNouns), g.Int(100, 999))
					return []any{k, g.Int(1, nCat(g.N)), name, price, g.Int(0, 500), g.Timestamp(2018, 2025)}
				},
			},
			{
				Name: "customers", HasID: true,
				DDL: idCol + `,
    first_name text NOT NULL,
    last_name  text NOT NULL,
    email      text NOT NULL UNIQUE,
    phone      text,
    city       text,
    created_at timestamptz NOT NULL DEFAULT now()`,
				Indexes: []string{idx("customers", "last_name")},
				Cols:    []string{"id", "first_name", "last_name", "email", "phone", "city", "created_at"},
				Rows:    nCust,
				Row: func(g *Gen, k int) []any {
					f, l := g.FirstName(), g.LastName()
					return []any{k, f, l, Email(f, l, k, "example.com"), g.Phone(), g.City(), g.Timestamp(2018, 2025)}
				},
			},
			{
				Name: "orders", HasID: true,
				DDL: idCol + `,
    customer_id integer NOT NULL,
    order_date  timestamptz NOT NULL DEFAULT now(),
    status      text NOT NULL CHECK (status IN ('new','paid','shipped','delivered','cancelled'))`,
				FKs:     []string{fk("orders", "customer_id", "customers")},
				Indexes: []string{idx("orders", "customer_id"), idx("orders", "order_date")},
				Cols:    []string{"id", "customer_id", "order_date", "status"},
				Rows:    nOrd,
				Row: func(g *Gen, k int) []any {
					return []any{k, g.Int(1, nCust(g.N)), g.Timestamp(2022, 2025), g.Pick(orderStatuses)}
				},
			},
			{
				Name: "order_items", HasID: true,
				DDL: idCol + `,
    order_id   integer NOT NULL,
    product_id integer NOT NULL,
    quantity   integer NOT NULL CHECK (quantity > 0),
    unit_price numeric(10,2) NOT NULL`,
				FKs:     []string{fk("order_items", "order_id", "orders"), fk("order_items", "product_id", "products")},
				Indexes: []string{idx("order_items", "order_id"), idx("order_items", "product_id")},
				Cols:    []string{"id", "order_id", "product_id", "quantity", "unit_price"},
				Rows:    nItem,
				Row: func(g *Gen, k int) []any {
					// Every order gets at least one line, the rest are spread randomly.
					order := k
					if k > nOrd(g.N) {
						order = g.Int(1, nOrd(g.N))
					}
					p := g.Int(1, nProd(g.N))
					price := g.Money(2, 750)
					if p <= len(g.prices) {
						price = g.prices[p-1]
					}
					return []any{k, order, p, g.Int(1, 5), price}
				},
			},
		},
		Views: []string{
			`CREATE VIEW {s}.order_totals AS
SELECT o.id AS order_id, o.customer_id, o.order_date, o.status,
       count(oi.id) AS lines,
       coalesce(sum(oi.quantity * oi.unit_price), 0) AS total
FROM {s}.orders o
LEFT JOIN {s}.order_items oi ON oi.order_id = o.id
GROUP BY o.id`,
			`CREATE VIEW {s}.customer_revenue AS
SELECT c.id AS customer_id, c.first_name, c.last_name, c.city,
       count(DISTINCT o.id) AS orders,
       coalesce(sum(oi.quantity * oi.unit_price), 0) AS revenue
FROM {s}.customers c
LEFT JOIN {s}.orders o ON o.customer_id = c.id AND o.status <> 'cancelled'
LEFT JOIN {s}.order_items oi ON oi.order_id = o.id
GROUP BY c.id`,
		},
	}
}

// ---------------------------------------------------------------- HR

func hr() *Template {
	nDept := func(n int) int { return len(departments) }
	nEmp := func(n int) int { return max(20, n) }
	nProj := func(n int) int { return max(5, n/10) }
	perEmp := func(n int) int { return min(2, nProj(n)) }
	nEP := func(n int) int { return nEmp(n) * perEmp(n) }

	return &Template{
		Name:        "HR",
		Description: "Departments, employees (with managers), projects and project assignments.",
		Tables: []Table{
			{
				Name: "departments", HasID: true,
				DDL: idCol + `,
    name     text NOT NULL UNIQUE,
    location text NOT NULL`,
				Cols: []string{"id", "name", "location"},
				Rows: nDept,
				Row: func(g *Gen, k int) []any {
					d := departments[k-1]
					return []any{k, d[0], d[1]}
				},
			},
			{
				Name: "employees", HasID: true,
				DDL: idCol + `,
    ` + employeeCodeDDL + `,
    first_name    text NOT NULL,
    last_name     text NOT NULL,
    email         text NOT NULL UNIQUE,
    hire_date     date NOT NULL,
    job_title     text NOT NULL,
    salary        numeric(10,2) NOT NULL,
    department_id integer NOT NULL,
    manager_id    integer`,
				FKs: []string{
					fk("employees", "department_id", "departments"),
					fk("employees", "manager_id", "employees"),
				},
				Indexes: []string{idx("employees", "department_id"), idx("employees", "manager_id")},
				Cols: []string{"id", "employee_code", "first_name", "last_name", "email", "hire_date", "job_title", "salary",
					"department_id", "manager_id"},
				Rows: nEmp,
				Row: func(g *Gen, k int) []any {
					f, l := g.FirstName(), g.LastName()
					var manager any // first employees are department heads without a manager
					title := g.Pick(jobTitles)
					dept := g.Int(1, nDept(g.N))
					if k <= nDept(g.N) {
						title, dept = "Head of department", k
					} else {
						manager = g.Int(1, min(k-1, max(nDept(g.N), g.N/10)))
					}
					return []any{k, EmployeeCode(k), f, l, Email(f, l, k, "company.example"), g.Date(2005, 2025),
						title, g.Money(2800, 9500), dept, manager}
				},
			},
			{
				Name: "projects", HasID: true,
				DDL: idCol + `,
    name       text NOT NULL,
    start_date date NOT NULL,
    end_date   date,
    budget     numeric(12,2)`,
				Cols: []string{"id", "name", "start_date", "end_date", "budget"},
				Rows: nProj,
				Row: func(g *Gen, k int) []any {
					start := g.Date(2020, 2025)
					var end any
					if g.Chance(0.7) {
						end = start.AddDate(0, 0, g.Int(30, 700))
					}
					return []any{k, fmt.Sprintf("%s %d", g.Pick(projectNames), k), start, end, g.Money(10000, 500000)}
				},
			},
			{
				Name: "employee_projects",
				DDL: `employee_id    integer NOT NULL,
    project_id     integer NOT NULL,
    role           text NOT NULL,
    hours_per_week integer NOT NULL,
    PRIMARY KEY (employee_id, project_id)`,
				FKs: []string{
					fk("employee_projects", "employee_id", "employees"),
					fk("employee_projects", "project_id", "projects"),
				},
				Indexes: []string{idx("employee_projects", "project_id")},
				Cols:    []string{"employee_id", "project_id", "role", "hours_per_week"},
				Rows:    nEP,
				Row: func(g *Gen, k int) []any {
					ne, np := nEmp(g.N), nProj(g.N)
					e := (k-1)%ne + 1
					j := (k - 1) / ne // 0..perEmp-1, so (e*3+j) gives distinct projects per employee
					return []any{e, (e*3+j)%np + 1, g.Pick(projectRoles), g.Int(4, 40)}
				},
			},
		},
		Views: []string{
			`CREATE VIEW {s}.department_overview AS
SELECT d.id, d.name, d.location,
       count(e.id) AS employees,
       round(avg(e.salary), 2) AS avg_salary
FROM {s}.departments d
LEFT JOIN {s}.employees e ON e.department_id = d.id
GROUP BY d.id`,
		},
	}
}

// ---------------------------------------------------------------- Library

func library() *Template {
	nAuth := func(n int) int { return max(10, n/5) }
	nBook := func(n int) int { return max(20, n) }
	nMem := func(n int) int { return max(10, n/2) }
	nLoan := func(n int) int { return nBook(n) * 2 }

	return &Template{
		Name:        "Library",
		Description: "Authors, books, members and loans (including open and overdue loans).",
		Tables: []Table{
			{
				Name: "authors", HasID: true,
				DDL: idCol + `,
    first_name text NOT NULL,
    last_name  text NOT NULL,
    birth_year integer,
    country    text`,
				Cols: []string{"id", "first_name", "last_name", "birth_year", "country"},
				Rows: nAuth,
				Row: func(g *Gen, k int) []any {
					return []any{k, g.FirstName(), g.LastName(), g.Int(1920, 1995), g.Pick(countries)}
				},
			},
			{
				Name: "books", HasID: true,
				DDL: idCol + `,
    author_id      integer NOT NULL,
    title          text NOT NULL,
    isbn           text NOT NULL UNIQUE,
    published_year integer,
    genre          text,
    pages          integer`,
				FKs:     []string{fk("books", "author_id", "authors")},
				Indexes: []string{idx("books", "author_id"), idx("books", "genre")},
				Cols:    []string{"id", "author_id", "title", "isbn", "published_year", "genre", "pages"},
				Rows:    nBook,
				Row: func(g *Gen, k int) []any {
					title := g.Pick(titleWords1) + " " + g.Pick(titleWords2)
					return []any{k, g.Int(1, nAuth(g.N)), title, fmt.Sprintf("978-90-%07d", k),
						g.Int(1950, 2025), g.Pick(genres), g.Int(80, 900)}
				},
			},
			{
				Name: "members", HasID: true,
				DDL: idCol + `,
    first_name text NOT NULL,
    last_name  text NOT NULL,
    email      text NOT NULL UNIQUE,
    city       text,
    joined_on  date NOT NULL`,
				Cols: []string{"id", "first_name", "last_name", "email", "city", "joined_on"},
				Rows: nMem,
				Row: func(g *Gen, k int) []any {
					f, l := g.FirstName(), g.LastName()
					return []any{k, f, l, Email(f, l, k, "example.com"), g.City(), g.Date(2010, 2025)}
				},
			},
			{
				Name: "loans", HasID: true,
				DDL: idCol + `,
    book_id     integer NOT NULL,
    member_id   integer NOT NULL,
    loaned_on   date NOT NULL,
    due_on      date NOT NULL,
    returned_on date`,
				FKs:     []string{fk("loans", "book_id", "books"), fk("loans", "member_id", "members")},
				Indexes: []string{idx("loans", "book_id"), idx("loans", "member_id")},
				Cols:    []string{"id", "book_id", "member_id", "loaned_on", "due_on", "returned_on"},
				Rows:    nLoan,
				Row: func(g *Gen, k int) []any {
					loaned := g.Date(2023, 2026)
					var returned any
					if g.Chance(0.85) {
						returned = loaned.AddDate(0, 0, g.Int(1, 40))
					}
					return []any{k, g.Int(1, nBook(g.N)), g.Int(1, nMem(g.N)), loaned, loaned.AddDate(0, 0, 21), returned}
				},
			},
		},
		Views: []string{
			`CREATE VIEW {s}.open_loans AS
SELECT l.id AS loan_id, b.title, m.first_name || ' ' || m.last_name AS member,
       l.loaned_on, l.due_on, (l.due_on < current_date) AS overdue
FROM {s}.loans l
JOIN {s}.books b   ON b.id = l.book_id
JOIN {s}.members m ON m.id = l.member_id
WHERE l.returned_on IS NULL`,
		},
	}
}

// ---------------------------------------------------------------- School

func school() *Template {
	nTeach := func(n int) int { return max(5, n/20) }
	nCourse := func(n int) int { return max(8, n/10) }
	nStud := func(n int) int { return max(20, n) }
	perStud := func(n int) int { return min(4, nCourse(n)) }
	nEnr := func(n int) int { return nStud(n) * perStud(n) }

	return &Template{
		Name:        "School",
		Description: "Teachers, courses, students and enrollments with grades.",
		Tables: []Table{
			{
				Name: "teachers", HasID: true,
				DDL: idCol + `,
    first_name text NOT NULL,
    last_name  text NOT NULL,
    email      text NOT NULL UNIQUE,
    subject    text NOT NULL`,
				Cols: []string{"id", "first_name", "last_name", "email", "subject"},
				Rows: nTeach,
				Row: func(g *Gen, k int) []any {
					f, l := g.FirstName(), g.LastName()
					return []any{k, f, l, Email(f, l, k, "school.example"), g.Pick(subjects)}
				},
			},
			{
				Name: "courses", HasID: true,
				DDL: idCol + `,
    teacher_id integer NOT NULL,
    name       text NOT NULL,
    credits    integer NOT NULL`,
				FKs:     []string{fk("courses", "teacher_id", "teachers")},
				Indexes: []string{idx("courses", "teacher_id")},
				Cols:    []string{"id", "teacher_id", "name", "credits"},
				Rows:    nCourse,
				Row: func(g *Gen, k int) []any {
					name := fmt.Sprintf("%s %d", subjects[(k-1)%len(subjects)], (k-1)/len(subjects)+1)
					return []any{k, g.Int(1, nTeach(g.N)), name, g.Int(1, 6)}
				},
			},
			{
				Name: "students", HasID: true,
				DDL: idCol + `,
    first_name text NOT NULL,
    last_name  text NOT NULL,
    email      text NOT NULL UNIQUE,
    birth_date date NOT NULL,
    city       text`,
				Cols: []string{"id", "first_name", "last_name", "email", "birth_date", "city"},
				Rows: nStud,
				Row: func(g *Gen, k int) []any {
					f, l := g.FirstName(), g.LastName()
					return []any{k, f, l, Email(f, l, k, "student.example"), g.Date(2004, 2010), g.City()}
				},
			},
			{
				Name: "enrollments",
				DDL: `student_id  integer NOT NULL,
    course_id   integer NOT NULL,
    enrolled_on date NOT NULL,
    grade       numeric(3,1) CHECK (grade BETWEEN 1 AND 10),
    PRIMARY KEY (student_id, course_id)`,
				FKs: []string{
					fk("enrollments", "student_id", "students"),
					fk("enrollments", "course_id", "courses"),
				},
				Indexes: []string{idx("enrollments", "course_id")},
				Cols:    []string{"student_id", "course_id", "enrolled_on", "grade"},
				Rows:    nEnr,
				Row: func(g *Gen, k int) []any {
					ns, nc := nStud(g.N), nCourse(g.N)
					s := (k-1)%ns + 1
					j := (k - 1) / ns
					var grade any
					if g.Chance(0.8) {
						grade = g.Grade()
					}
					return []any{s, (s*7+j)%nc + 1, g.Date(2024, 2025), grade}
				},
			},
		},
		Views: []string{
			`CREATE VIEW {s}.course_results AS
SELECT c.id AS course_id, c.name AS course, t.first_name || ' ' || t.last_name AS teacher,
       count(e.student_id) AS students,
       round(avg(e.grade), 1) AS avg_grade
FROM {s}.courses c
JOIN {s}.teachers t ON t.id = c.teacher_id
LEFT JOIN {s}.enrollments e ON e.course_id = c.id
GROUP BY c.id, t.id`,
		},
	}
}
