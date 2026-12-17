package main

import (
	"fmt"
	"sort"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// rowsOfTable gives all rows of a table as its Row makes them (the plain way).
func rowsOfTable(tb Table, g *Gen, n int) [][]any {
	out := make([][]any, 0, tb.Rows(n))
	for k := 1; k <= tb.Rows(n); k++ {
		out = append(out, tb.Row(g, k))
	}
	return out
}

// rowsOfLeaf gives the rows a leaf partition loads.
func rowsOfLeaf(p Partition, g *Gen, n int) [][]any {
	var out [][]any
	p.Fill(g, n, func(r []any) bool { out = append(out, r); return true })
	return out
}

func sortByID(rows [][]any) {
	sort.Slice(rows, func(i, j int) bool { return rows[i][0].(int) < rows[j][0].(int) })
}

func partTable(t *Template, set, name string) Table {
	for _, tb := range t.Tables {
		if tb.Schema == set && tb.Name == name {
			return tb
		}
	}
	Fail("no table " + set + "." + name)
	return Table{}
}

var _ = Describe("Partitioning", func() {
	t := TemplateByName("Partitioning")
	const n = 100 // Small: 1,000 orders and 5,000 lines per set

	It("makes six schemas from one name", func() {
		o := Options{Schema: "part", Template: t}
		Expect(o.SchemaNames()).To(Equal([]string{"part_plain", "part_range", "part_list", "part_hash", "part_sub", "part_rw_range"}))
		Expect(o.Validate()).To(Succeed())
	})

	It("has 360 rows per unit of size, the same in every set", func() {
		Expect(totalRows(t, 1000)).To(Equal(360_000))
		for _, set := range partSets {
			Expect(partTable(t, set, "orders").Rows(1000)).To(Equal(10_000))
			Expect(partTable(t, set, "order_lines").Rows(1000)).To(Equal(50_000))
		}
	})

	It("gives ten orders together always 50 lines", func() {
		for a := 0; a < 1000; a++ {
			sum := 0
			for k := 10*a + 1; k <= 10*a+10; k++ {
				Expect(linesOf(k)).To(BeNumerically(">=", 1))
				Expect(linesOf(k)).To(BeNumerically("<=", 9))
				sum += linesOf(k)
			}
			Expect(sum).To(Equal(50))
		}
	})

	It("routes a bigint to the same hash partition as PostgreSQL", func() {
		// Taken from PostgreSQL 16: the partition each id went to with
		// PARTITION BY HASH (id), MODULUS 8 and MODULUS 4.
		want := map[int64][2]uint64{
			1: {0, 0}, 2: {2, 2}, 3: {1, 1}, 4: {3, 3}, 5: {5, 1}, 6: {3, 3}, 7: {7, 3}, 8: {5, 1},
			9: {5, 1}, 10: {7, 3}, 11: {1, 1}, 12: {4, 0}, 13: {6, 2}, 14: {0, 0}, 15: {3, 3}, 16: {0, 0},
			4711: {3, 3}, 12345: {4, 0}, 49999: {3, 3},
		}
		for id, r := range want {
			Expect(pgHashBigint(id)%8).To(Equal(r[0]), "id %d modulus 8", id)
			Expect(pgHashBigint(id)%4).To(Equal(r[1]), "id %d modulus 4", id)
		}
		Expect(pgHashBigint(99_999_990) % 8).To(Equal(uint64(4)))
		Expect(pgHashBigint(100_000_000) % 8).To(Equal(uint64(4)))
		Expect(pgHashBigint(1_000_000_007) % 8).To(Equal(uint64(2)))
	})

	It("loads exactly the same rows into every set", func() {
		g := NewGen(n, 42)
		for _, name := range []string{"orders", "order_lines"} {
			plain := rowsOfTable(partTable(t, setPlain, name), g, n)
			for _, set := range partSets[1:] {
				tb := partTable(t, set, name)
				var got [][]any
				if len(tb.Partitions) == 0 {
					got = rowsOfTable(tb, g, n)
				} else {
					for _, lf := range tb.Leaves() {
						got = append(got, rowsOfLeaf(lf, g, n)...)
					}
				}
				Expect(got).To(HaveLen(len(plain)), "%s.%s", set, name)
				sortByID(got)
				Expect(got).To(Equal(plain), "%s.%s", set, name)
			}
		}
	})

	It("puts every row in the partition its bounds say", func() {
		g := NewGen(n, 7)
		date := func(row []any) time.Time {
			d, err := time.Parse("2006-01-02", row[2].(string))
			Expect(err).NotTo(HaveOccurred())
			return d
		}
		group := colIndex(partLineCols, "product_group")
		for _, set := range partSets {
			for _, name := range []string{"orders", "order_lines"} {
				tb := partTable(t, set, name)
				for _, lf := range tb.Leaves() {
					rows := rowsOfLeaf(lf, g, n)
					var y, m, mod, rem int
					fmt.Sscanf(lf.Bound, "FOR VALUES FROM ('%d-%d-01')", &y, &m)
					switch {
					case y > 0 && (set == setRange || set == setRWRange):
						from := time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
						to := from.AddDate(0, 1, 0)
						for _, r := range rows {
							Expect(date(r)).To(BeTemporally(">=", from), lf.Name)
							Expect(date(r)).To(BeTemporally("<", to), lf.Name)
						}
					case set == setList:
						for _, r := range rows {
							if lf.Bound == "DEFAULT" {
								Expect(r[group]).To(BeElementOf("Sports", "Office", "Beauty"), lf.Name)
							} else {
								Expect(lf.Bound).To(Equal(fmt.Sprintf("FOR VALUES IN ('%s')", r[group])))
							}
						}
					case set == setHash || set == setSub:
						_, err := fmt.Sscanf(lf.Bound, "FOR VALUES WITH (MODULUS %d, REMAINDER %d)", &mod, &rem)
						Expect(err).NotTo(HaveOccurred(), lf.Bound)
						for _, r := range rows {
							Expect(pgHashBigint(int64(r[1].(int)))%uint64(mod)).To(Equal(uint64(rem)), lf.Name)
						}
						if set == setSub {
							var yr int
							fmt.Sscanf(lf.Name, "order_lines_%d_hash", &yr)
							for _, r := range rows {
								Expect(date(r).Year()).To(Equal(yr), lf.Name)
							}
						}
					default:
						Fail("unexpected leaf " + set + "." + lf.Name + ": " + lf.Bound)
					}
				}
			}
		}
	})

	It("keeps orders and their lines consistent", func() {
		g := NewGen(n, 3)
		orders := rowsOfTable(partTable(t, setPlain, "orders"), g, n)
		lines := rowsOfTable(partTable(t, setPlain, "order_lines"), g, n)
		var linesTotal int64
		byOrder := map[int]int64{}
		for _, l := range lines {
			var c1, c2 int64
			fmt.Sscanf(l[10].(string), "%d.%d", &c1, &c2)
			byOrder[l[1].(int)] += c1*100 + c2
			linesTotal += c1*100 + c2
			Expect(l[0]).To(Equal(l[1].(int)*10 + l[3].(int))) // line id = order * 10 + line_no
			Expect(l[2]).To(Equal(orders[l[1].(int)-1][2]))    // the order's date
		}
		for _, o := range orders {
			var c1, c2 int64
			fmt.Sscanf(o[8].(string), "%d.%d", &c1, &c2)
			Expect(c1*100+c2).To(Equal(byOrder[o[0].(int)]), "order %d", o[0])
		}
		Expect(linesTotal).To(BeNumerically(">", 0))
		Expect(orders[0][2]).To(Equal("2024-01-01"))
		Expect(orders[len(orders)-1][2]).To(HavePrefix("2026-12-")) // the last days (fewer orders than days at Small)
	})

	It("gives the same data for the same seed and other data for another seed", func() {
		tb := partTable(t, setPlain, "order_lines")
		a, b, c := NewGen(n, 11), NewGen(n, 11), NewGen(n, 12)
		Expect(rowsOfTable(tb, a, n)).To(Equal(rowsOfTable(tb, b, n)))
		Expect(rowsOfTable(tb, a, n)).NotTo(Equal(rowsOfTable(tb, c, n)))
	})

	It("uses a demo order that exists at every size", func() {
		for _, size := range []int{1, 100, 1000, 10_000_000} {
			v := t.Values(size)
			var k int
			fmt.Sscan(v["demo_order"], &k)
			Expect(k).To(BeNumerically(">=", 1))
			Expect(k).To(BeNumerically("<=", partOrders(size)))
			Expect(v["demo_order_date"]).To(Equal(partDates[orderDay(k, partOrders(size))]))
		}
	})

	It("creates the partitions after their table, with the partition key in the primary key", func() {
		o := Options{Schema: "part", Template: t, Size: 1000, Views: true, Indexes: true, ForeignKeys: true}
		sql := PreviewSQL(o)
		Expect(sql).To(ContainSubstring(`CREATE TABLE "part_range".order_lines_2025_03 PARTITION OF "part_range".order_lines FOR VALUES FROM ('2025-03-01') TO ('2025-04-01')`))
		Expect(sql).To(ContainSubstring(`CREATE TABLE "part_list".order_lines_other PARTITION OF "part_list".order_lines DEFAULT`))
		Expect(sql).To(ContainSubstring(`CREATE TABLE "part_sub".order_lines_2026 PARTITION OF "part_sub".order_lines FOR VALUES FROM ('2026-01-01') TO ('2027-01-01') PARTITION BY HASH (order_id)`))
		Expect(sql).To(ContainSubstring(`CREATE TABLE "part_sub".order_lines_2026_hash_3 PARTITION OF "part_sub".order_lines_2026 FOR VALUES WITH (MODULUS 4, REMAINDER 3)`))
		Expect(sql).To(ContainSubstring("PRIMARY KEY (id, order_date, order_id)\n) PARTITION BY RANGE (order_date)"))
		Expect(sql).To(ContainSubstring(`FOREIGN KEY (order_id, order_date) REFERENCES "part_rw_range".orders (id, order_date)`))
		Expect(sql).To(ContainSubstring(`WHERE o.id = 5000 AND o.order_date = DATE '2025-07-01'`))
		Expect(sql).To(ContainSubstring(`COMMENT ON SCHEMA "part_hash" IS 'Partitioning demo, set hash:`))
		for _, set := range []string{"plain", "range", "list", "hash", "sub", "rw_range"} {
			for _, view := range []string{"data_fingerprint", "partitions", "demo_01_one_order", "demo_02_one_month",
				"demo_03_one_group", "demo_04_revenue_per_month", "demo_05_revenue_single_month", "demo_06_one_order_with_date"} {
				Expect(sql).To(ContainSubstring(`CREATE VIEW "part_%s".%s AS`, set, view))
			}
		}
	})
})
