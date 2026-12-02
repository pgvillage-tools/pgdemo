package main

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// generateRows makes all rows of a template, as a run would (one generator,
// tables in order).
func generateRows(t *Template, size int, seed uint64) map[string][][]any {
	g := NewGen(size, seed)
	g.loc = t.Locale
	rows := map[string][][]any{}
	for _, tb := range t.Tables {
		for k := 1; k <= tb.Rows(size); k++ {
			rows[tb.Name] = append(rows[tb.Name], tb.Row(g, k))
		}
	}
	return rows
}

func colIndex(cols []string, name string) int {
	for i, c := range cols {
		if c == name {
			return i
		}
	}
	return -1
}

var ewkt = regexp.MustCompile(`^SRID=28992;(POINT|LINESTRING|POLYGON)\((.*)\)$`)

// parseGeometry reads the EWKT that pgdemo writes: the kind and the points
// (for a polygon the ring, the first point repeated at the end).
func parseGeometry(s string) (string, []xy) {
	m := ewkt.FindStringSubmatch(s)
	Expect(m).NotTo(BeNil(), "not EWKT: %s", s)
	body := m[2]
	if m[1] == "POLYGON" {
		body = strings.TrimSuffix(strings.TrimPrefix(body, "("), ")")
	}
	var pts []xy
	for _, c := range strings.Split(body, ",") {
		f := strings.Fields(c)
		Expect(f).To(HaveLen(2), s)
		x, err1 := strconv.ParseFloat(f[0], 64)
		y, err2 := strconv.ParseFloat(f[1], 64)
		Expect(err1).NotTo(HaveOccurred())
		Expect(err2).NotTo(HaveOccurred())
		pts = append(pts, xy{x, y})
	}
	return m[1], pts
}

func turn(o, a, b xy) float64 { return (a.x-o.x)*(b.y-o.y) - (a.y-o.y)*(b.x-o.x) }

// ringIsSimple: closed, an area, and no two edges that are not neighbours cross.
func ringIsSimple(ring []xy) bool {
	n := len(ring) - 1
	if n < 3 || ring[0] != ring[n] {
		return false
	}
	area := 0.0
	for i := 0; i < n; i++ {
		area += ring[i].x*ring[i+1].y - ring[i+1].x*ring[i].y
		for j := i + 2; j < n; j++ {
			if i == 0 && j == n-1 {
				continue
			}
			p1, p2, q1, q2 := ring[i], ring[i+1], ring[j], ring[j+1]
			d1, d2, d3, d4 := turn(q1, q2, p1), turn(q1, q2, p2), turn(p1, p2, q1), turn(p1, p2, q2)
			if ((d1 > 0) != (d2 > 0)) && d1 != 0 && d2 != 0 && ((d3 > 0) != (d4 > 0)) && d3 != 0 && d4 != 0 {
				return false
			}
		}
	}
	return math.Abs(area) >= 1
}

func pointInRing(p xy, ring []xy) bool {
	in := false
	for i, j := 0, len(ring)-2; i < len(ring)-1; j, i = i, i+1 {
		a, b := ring[i], ring[j]
		if (a.y > p.y) != (b.y > p.y) && p.x < (b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x {
			in = !in
		}
	}
	return in
}

// fakeTx answers the two catalog queries of checkExtensions. It embeds pgx.Tx,
// so it is a pgx.Tx; only Exec and QueryRow are used.
type fakeTx struct {
	pgx.Tx
	installed []string // schema, version; nil: not installed
	available string   // "": not available on the server
	execs     []string
}

type fakeRow struct {
	vals []string
	err  error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i, d := range dest {
		*(d.(*string)) = r.vals[i]
	}
	return nil
}

func (f *fakeTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	f.execs = append(f.execs, sql)
	return pgconn.CommandTag{}, nil
}

func (f *fakeTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	switch {
	case strings.Contains(sql, "pg_extension") && f.installed == nil:
		return fakeRow{err: pgx.ErrNoRows}
	case strings.Contains(sql, "pg_extension"):
		return fakeRow{vals: f.installed}
	case f.available == "":
		return fakeRow{err: pgx.ErrNoRows}
	}
	return fakeRow{vals: []string{f.available}}
}

var _ = Describe("PostGIS municipality", func() {
	t := TemplateByName("PostGIS municipality")

	for _, size := range []int{100, 1000} {
		size := size
		Context("at size "+strconv.Itoa(size), func() {
			var rows map[string][][]any
			BeforeEach(func() { rows = generateRows(t, size, 42) })
			geom := func(table string, id int) []xy {
				_, pts := parseGeometry(rows[table][id-1][colIndex(findTable(t, table).Cols, "geom")].(string))
				return pts
			}

			It("writes valid geometry inside the municipality", func() {
				for _, tb := range t.Tables {
					gi := colIndex(tb.Cols, "geom")
					if gi < 0 {
						continue
					}
					for i, r := range rows[tb.Name] {
						kind, pts := parseGeometry(r[gi].(string))
						for _, p := range pts {
							Expect(p.x).To(BeNumerically(">=", gisMinX), "%s %d", tb.Name, i+1)
							Expect(p.x).To(BeNumerically("<=", gisMinX+gisSpan), "%s %d", tb.Name, i+1)
							Expect(p.y).To(BeNumerically(">=", gisMinY), "%s %d", tb.Name, i+1)
							Expect(p.y).To(BeNumerically("<=", gisMinY+gisSpan), "%s %d", tb.Name, i+1)
						}
						if kind == "POLYGON" {
							Expect(ringIsSimple(pts)).To(BeTrue(), "%s %d: %s", tb.Name, i+1, r[gi])
						}
						if kind == "LINESTRING" {
							Expect(len(pts)).To(BeNumerically(">=", 2))
						}
					}
				}
			})

			It("puts every address inside its building", func() {
				for _, a := range rows["addresses"] {
					_, p := parseGeometry(a[7].(string))
					Expect(pointInRing(p[0], geom("buildings", a[1].(int)))).To(BeTrue(), "address %v", a[0])
				}
			})

			It("puts every building inside its parcel and its district", func() {
				for _, b := range rows["buildings"] {
					id := b[0].(int)
					corners := geom("buildings", id)
					for _, p := range corners[:4] {
						Expect(pointInRing(p, geom("parcels", id))).To(BeTrue(), "building %d", id)
					}
					centre := xy{(corners[0].x + corners[2].x) / 2, (corners[0].y + corners[2].y) / 2}
					Expect(pointInRing(centre, geom("districts", b[1].(int)))).To(BeTrue(), "building %d", id)
				}
			})
		})
	}

	It("has a GiST index on every geometry column", func() {
		for _, tb := range t.Tables {
			if colIndex(tb.Cols, "geom") >= 0 {
				Expect(tb.Indexes).To(ContainElement("CREATE INDEX ON {s}."+tb.Name+" USING gist (geom)"), tb.Name)
			}
		}
	})

	Describe("the PostGIS check", func() {
		o := Options{Template: t, Schema: "gis", Conn: ConnSettings{Database: "lab"}}
		var logged []string
		var r RunReporter
		BeforeEach(func() {
			logged = nil
			r = RunReporter{Log: func(s string) { logged = append(logged, s) }, Progress: func(float64, string) {}}
		})

		It("uses the schema PostGIS is installed in", func() {
			tx := &fakeTx{installed: []string{"gis tools", "3.4.2"}}
			Expect(checkExtensions(context.Background(), tx, o, r)).To(Succeed())
			Expect(tx.execs).To(Equal([]string{`SET LOCAL search_path TO "gis tools"`}))
			Expect(logged).To(Equal([]string{"Extension postgis 3.4.2 found in schema gis tools"}))
		})

		DescribeTable("stops before anything is created",
			func(tx *fakeTx, want string) {
				err := checkExtensions(context.Background(), tx, o, r)
				var ee *ExtensionError
				Expect(errors.As(err, &ee)).To(BeTrue())
				Expect(err.Error()).To(ContainSubstring(want))
				Expect(tx.execs).To(BeEmpty())
			},
			Entry("available but not installed", &fakeTx{available: "3.4.2"}, "a superuser runs CREATE EXTENSION postgis; in it"),
			Entry("not on the server", &fakeTx{}, "installs the postgis package"),
			Entry("older than 3.0", &fakeTx{installed: []string{"public", "2.5.5"}}, "ALTER EXTENSION postgis UPDATE"),
		)

		It("does nothing for a template without extensions", func() {
			tx := &fakeTx{}
			Expect(checkExtensions(context.Background(), tx, Options{Template: TemplateByName("HR")}, r)).To(Succeed())
			Expect(tx.execs).To(BeEmpty())
		})
	})
})
