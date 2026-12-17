package main

import (
	"fmt"
	"math/bits"
	"strings"
	"time"
)

// ---------------------------------------------------------------- Partitioning
//
// A demo of table partitioning: the same orders and order lines in six
// schemas ("sets"), each stored differently. The demo query never changes;
// only the search_path does:
//
//	<name>_plain     nothing partitioned (the baseline)
//	<name>_range     order_lines RANGE on order_date, one partition per month
//	<name>_list      order_lines LIST on product_group, with a DEFAULT partition
//	<name>_hash      order_lines HASH on order_id, 8 partitions
//	<name>_sub       order_lines RANGE per year, each HASH on order_id (3 x 4)
//	<name>_rw_range  "real world": orders and order_lines both RANGE per month
//
// Every set has exactly the same rows. So no row may depend on the order in
// which rows are generated: every value is computed from (seed, order, line)
// with its own small random generator. The leaves of a partitioned table can
// then be loaded one by one, in any order, with the same data as the plain set.
//
// Orders are numbered in date order (as in most real systems): order k is on
// day (k-1) * days / orders after 2024-01-01, so a month is a block of order
// numbers. Order k has linesOf(k) lines (1 to 9, 5 on average); line j of
// order k has id k*10 + j.

// Sets: the suffix of the schema and what is partitioned in it.
const (
	setPlain   = ""         // main schema, MainSuffix "plain"
	setRange   = "range"    // order_lines RANGE per month
	setList    = "list"     // order_lines LIST on product_group
	setHash    = "hash"     // order_lines HASH on order_id
	setSub     = "sub"      // order_lines RANGE per year -> HASH on order_id
	setRWRange = "rw_range" // orders and order_lines RANGE per month
)

var partSets = []string{setPlain, setRange, setList, setHash, setSub, setRWRange}

var (
	partFirstDay = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	partYears    = []int{2024, 2025, 2026}
)

const (
	partDays      = 1096 // 2024-01-01 .. 2026-12-31 (2024 is a leap year)
	partHashParts = 8    // partitions of the hash set
	partSubHash   = 4    // hash partitions per year in the sub set
	partProducts  = 240  // products in the catalogue
)

func partOrders(n int) int { return 10 * n }
func partLines(n int) int  { return 50 * n } // 5 lines per order on average, exactly (see linesOf)
func partCustomers(n int) int {
	return max(100, 2*n)
}

// linesOf is the number of lines of order k: 1 to 9. Within every block of ten
// orders (k = 10a+1 .. 10a+10) the ten values of the pattern each occur once,
// so ten orders always have 50 lines and the count depends only on the size.
var linePattern = [10]int{3, 7, 5, 1, 9, 4, 6, 2, 8, 5}

func linesOf(k int) int { return linePattern[(7*k+3*((k-1)/10))%10] }

// orderDay is the day number (0 = 2024-01-01) of order k of nOrders.
func orderDay(k, nOrders int) int { return int(int64(k-1) * partDays / int64(nOrders)) }

// firstOrderOn is the first order on day d or later (nOrders+1 if none).
func firstOrderOn(d, nOrders int) int {
	if d >= partDays {
		return nOrders + 1
	}
	return int((int64(d)*int64(nOrders)+partDays-1)/partDays) + 1
}

// dayOf is the day number of a date.
func dayOf(t time.Time) int { return int(t.Sub(partFirstDay).Hours() / 24) }

// partDates holds the dates as text, one per day.
var partDates = func() []string {
	out := make([]string, partDays)
	for d := range out {
		out[d] = partFirstDay.AddDate(0, 0, d).Format("2006-01-02")
	}
	return out
}()

// ---------------------------------------------------------------- PostgreSQL's hash

// pgHashBigint is the hash PostgreSQL uses to route a bigint to a HASH
// partition: hashint8extended with the partition seed, combined as in
// compute_partition_hash_value (src/backend/partitioning/partbounds.c). The row
// goes to the partition with remainder pgHashBigint(v) % modulus. Checked
// against PostgreSQL 16 for order ids 1 to 50,000 (modulus 8 and 4); the hash
// of hash partitioning cannot change between versions (pg_upgrade keeps the data).
func pgHashBigint(v int64) uint64 {
	lo, hi := uint32(v), uint32(v>>32)
	if v >= 0 {
		lo ^= hi
	} else {
		lo ^= ^hi
	}
	h := pgHashUint32Extended(lo, 0x7A5B22367996DCFD) // HASH_PARTITION_SEED
	var row uint64                                    // hash_combine64(0, h)
	row ^= h + 0x49a0f4dd15e5a8e3 + (row << 54) + (row >> 7)
	return row
}

// pgHashUint32Extended is hash_bytes_uint32_extended (src/common/hashfn.c):
// Bob Jenkins' lookup3 for one 32-bit value with a 64-bit seed.
func pgHashUint32Extended(k uint32, seed uint64) uint64 {
	rot := bits.RotateLeft32
	a := uint32(0x9e3779b9 + 4 + 3923095)
	b, c := a, a
	if seed != 0 {
		a += uint32(seed >> 32)
		b += uint32(seed)
		a -= c
		a ^= rot(c, 4)
		c += b
		b -= a
		b ^= rot(a, 6)
		a += c
		c -= b
		c ^= rot(b, 8)
		b += a
		a -= c
		a ^= rot(c, 16)
		c += b
		b -= a
		b ^= rot(a, 19)
		a += c
		c -= b
		c ^= rot(b, 4)
		b += a
	}
	a += k
	c ^= b
	c -= rot(b, 14)
	a ^= c
	a -= rot(c, 11)
	b ^= a
	b -= rot(a, 25)
	c ^= b
	c -= rot(b, 16)
	a ^= c
	a -= rot(c, 4)
	b ^= a
	b -= rot(a, 14)
	c ^= b
	c -= rot(b, 24)
	return uint64(b)<<32 | uint64(c)
}

// ---------------------------------------------------------------- values per row

// prand is a small random generator (splitmix64) for one row: the same
// (seed, kind, number) always gives the same values.
type prand struct{ s uint64 }

func mix64(z uint64) uint64 {
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

func newPrand(seed, kind, num uint64) prand {
	return prand{s: mix64(seed ^ mix64(kind+0x51ED2701) ^ num*0x9E3779B97F4A7C15)}
}

func (r *prand) next() uint64 {
	r.s += 0x9E3779B97F4A7C15
	return mix64(r.s)
}

func (r *prand) intn(n int) int            { return int(r.next() % uint64(n)) }
func (r *prand) pick(list []string) string { return list[r.intn(len(list))] }

// weighted picks an index by weight (in percent or any unit).
func (r *prand) weighted(weights []int) int {
	sum := 0
	for _, w := range weights {
		sum += w
	}
	x := r.intn(sum)
	for i, w := range weights {
		if x < w {
			return i
		}
		x -= w
	}
	return len(weights) - 1
}

const (
	kindOrder = iota + 1
	kindLine
	kindCustomer
)

// cents writes an amount in cents as numeric text: 12345 -> "123.45".
func cents(c int64) string { return fmt.Sprintf("%d.%02d", c/100, c%100) }

// Product groups. The first five each have their own partition in the list
// set; the other three are rarer and go to the DEFAULT partition.
var partGroups = []struct {
	name, code string
	slots      int // out of 50: the share of the catalogue
	nouns      []string
	minCents   int64
	maxCents   int64
}{
	{"Electronics", "ELE", 9, []string{"Headphones", "Speaker", "Charger", "Monitor", "Keyboard", "Camera", "Router", "Tablet"}, 1500, 89900},
	{"Books", "BOO", 9, []string{"Novel", "Cookbook", "Atlas", "Biography", "Thriller", "Travel Guide", "Comic", "Dictionary"}, 799, 4999},
	{"Garden", "GAR", 9, []string{"Hose", "Rake", "Planter", "Lawn Mower", "Parasol", "Bird House", "Shears", "Bench"}, 499, 39900},
	{"Kitchen", "KIT", 9, []string{"Kettle", "Blender", "Pan", "Knife Set", "Coffee Maker", "Toaster", "Mug", "Cutting Board"}, 399, 24900},
	{"Toys", "TOY", 9, []string{"Puzzle", "Building Set", "Doll", "Race Car", "Board Game", "Kite", "Robot", "Teddy Bear"}, 599, 12900},
	{"Sports", "SPO", 2, []string{"Yoga Mat", "Football", "Dumbbells", "Tennis Racket"}, 999, 19900},
	{"Office", "OFF", 2, []string{"Desk Lamp", "Notebook", "Stapler", "Office Chair"}, 299, 29900},
	{"Beauty", "BEA", 1, []string{"Shampoo", "Face Cream", "Perfume", "Hair Dryer"}, 399, 8900},
}

const partListGroups = 5 // groups with their own partition in the list set

var partAdjectives = []string{"Classic", "Compact", "Deluxe", "Eco", "Premium", "Smart", "Pro", "Mini", "Ultra", "Basic"}

// partProduct is one product of the catalogue. The catalogue is the same for
// every seed (only which products are ordered depends on the seed).
type partProduct struct {
	group, code, name string
	price             int64 // cents
	inList            bool  // group has its own partition in the list set
}

var partCatalogue = func() []partProduct {
	slot := make([]int, 0, 50)
	for gi, gr := range partGroups {
		for range gr.slots {
			slot = append(slot, gi)
		}
	}
	out := make([]partProduct, partProducts+1) // 1-based
	for p := 1; p <= partProducts; p++ {
		gi := slot[p%50]
		gr := partGroups[gi]
		h := mix64(uint64(p) * 0x2545F4914F6CDD1D)
		price := gr.minCents + int64(h%uint64(gr.maxCents-gr.minCents))
		price = price/100*100 + 99 // prices end in .99
		if price > gr.maxCents {
			price -= 100
		}
		out[p] = partProduct{
			group:  gr.name,
			code:   fmt.Sprintf("%s-%04d", gr.code, p),
			name:   partAdjectives[(h>>20)%uint64(len(partAdjectives))] + " " + gr.nouns[(h>>32)%uint64(len(gr.nouns))],
			price:  price,
			inList: gi < partListGroups,
		}
	}
	return out
}()

// partLine is line j of order k.
type partLine struct {
	product  int
	quantity int64
	discount int64 // percent
	amount   int64 // cents
}

func partLineOf(seed uint64, k, j int) partLine {
	r := newPrand(seed, kindLine, uint64(k)*16+uint64(j))
	p := 1 + r.intn(partProducts)
	q := int64(1 + r.weighted([]int{50, 25, 12, 8, 5}))
	d := []int64{0, 5, 10, 15}[r.weighted([]int{70, 15, 10, 5})]
	price := partCatalogue[p].price
	return partLine{product: p, quantity: q, discount: d, amount: (q*price*(100-d) + 50) / 100}
}

// partProductOf is only the product of line j of order k (the first value its
// generator draws), for routing lines in the list set without making the row.
func partProductOf(seed uint64, k, j int) int {
	r := newPrand(seed, kindLine, uint64(k)*16+uint64(j))
	return 1 + r.intn(partProducts)
}

func partOrderRow(seed uint64, n, k int) []any {
	nOrders := partOrders(n)
	day := orderDay(k, nOrders)
	r := newPrand(seed, kindOrder, uint64(k))
	cust := 1 + r.intn(partCustomers(n))
	channel := []string{"web", "shop", "phone"}[r.weighted([]int{60, 30, 10})]
	age := partDays - 1 - day // days before 2026-12-31
	var status string
	switch {
	case age < 3:
		status = []string{"new", "paid"}[r.intn(2)]
	case age < 14:
		status = []string{"paid", "shipped", "delivered"}[r.weighted([]int{20, 40, 40})]
	default:
		status = []string{"delivered", "cancelled"}[r.weighted([]int{96, 4})]
	}
	c := newPrand(seed, kindCustomer, uint64(cust))
	name := c.pick(firstNames) + " " + c.pick(lastNames)
	city := c.pick(cities)
	var total int64
	for j := 1; j <= linesOf(k); j++ {
		total += partLineOf(seed, k, j).amount
	}
	return []any{k, fmt.Sprintf("ORD-%s-%06d", partDates[day][:4], k), partDates[day], status, cust, name, city, channel, cents(total)}
}

func partLineRow(seed uint64, n, k, j int) []any {
	l := partLineOf(seed, k, j)
	p := partCatalogue[l.product]
	return []any{k*10 + j, k, partDates[orderDay(k, partOrders(n))], j, p.group, p.code, p.name,
		l.quantity, cents(p.price), fmt.Sprintf("%d.0", l.discount), cents(l.amount)}
}

// partLineAt is the k-th line of all lines (1-based): the order and line number.
// Ten orders always have 50 lines, so the block of ten orders is known at once.
func partLineAt(k int) (order, line int) {
	block := (k - 1) / 50
	rest := (k-1)%50 + 1
	for o := block*10 + 1; ; o++ {
		if rest <= linesOf(o) {
			return o, rest
		}
		rest -= linesOf(o)
	}
}

// ---------------------------------------------------------------- the leaves

// orderRange is the block of orders from day d1 up to (not including) day d2.
func orderRange(n, d1, d2 int) (int, int) {
	no := partOrders(n)
	return firstOrderOn(d1, no), firstOrderOn(d2, no) - 1
}

func fillOrders(d1, d2 int) func(g *Gen, n int, yield func([]any) bool) {
	return func(g *Gen, n int, yield func([]any) bool) {
		k1, k2 := orderRange(n, d1, d2)
		for k := k1; k <= k2; k++ {
			if !yield(partOrderRow(g.seed, n, k)) {
				return
			}
		}
	}
}

// fillLines gives the lines of the orders from day d1 up to day d2 for which
// keep(order, line) is true (nil: all).
func fillLines(d1, d2 int, keep func(seed uint64, k, j int) bool) func(g *Gen, n int, yield func([]any) bool) {
	return func(g *Gen, n int, yield func([]any) bool) {
		k1, k2 := orderRange(n, d1, d2)
		for k := k1; k <= k2; k++ {
			for j := 1; j <= linesOf(k); j++ {
				if keep != nil && !keep(g.seed, k, j) {
					continue
				}
				if !yield(partLineRow(g.seed, n, k, j)) {
					return
				}
			}
		}
	}
}

func hashKeep(modulus, remainder int) func(seed uint64, k, j int) bool {
	return func(_ uint64, k, _ int) bool { return pgHashBigint(int64(k))%uint64(modulus) == uint64(remainder) }
}

// monthBounds are the 36 months: day numbers, partition suffix and bound.
type monthBound struct {
	d1, d2   int
	suffix   string // 2024_01
	from, to string // 2024-01-01, 2024-02-01
}

var partMonths = func() []monthBound {
	var out []monthBound
	for _, y := range partYears {
		for m := 1; m <= 12; m++ {
			from := time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
			to := from.AddDate(0, 1, 0)
			out = append(out, monthBound{dayOf(from), dayOf(to), fmt.Sprintf("%d_%02d", y, m),
				from.Format("2006-01-02"), to.Format("2006-01-02")})
		}
	}
	return out
}()

func monthPartitions(table string, fill func(d1, d2 int) func(g *Gen, n int, yield func([]any) bool)) []Partition {
	var ps []Partition
	for _, m := range partMonths {
		ps = append(ps, Partition{
			Name:  table + "_" + m.suffix,
			Bound: fmt.Sprintf("FOR VALUES FROM ('%s') TO ('%s')", m.from, m.to),
			Fill:  fill(m.d1, m.d2),
		})
	}
	return ps
}

func linePartitions(set string) (by string, ps []Partition) {
	switch set {
	case setRange, setRWRange:
		return "RANGE (order_date)", monthPartitions("order_lines", func(d1, d2 int) func(*Gen, int, func([]any) bool) {
			return fillLines(d1, d2, nil)
		})
	case setList:
		for i, gr := range partGroups[:partListGroups] {
			ps = append(ps, Partition{
				Name:  "order_lines_" + strings.ToLower(gr.name),
				Bound: fmt.Sprintf("FOR VALUES IN ('%s')", gr.name),
				Fill: fillLines(0, partDays, func(seed uint64, k, j int) bool {
					return partCatalogue[partProductOf(seed, k, j)].group == partGroups[i].name
				}),
			})
		}
		ps = append(ps, Partition{
			Name:  "order_lines_other",
			Bound: "DEFAULT",
			Fill: fillLines(0, partDays, func(seed uint64, k, j int) bool {
				return !partCatalogue[partProductOf(seed, k, j)].inList
			}),
		})
		return "LIST (product_group)", ps
	case setHash:
		for r := 0; r < partHashParts; r++ {
			ps = append(ps, Partition{
				Name:  fmt.Sprintf("order_lines_hash_%d", r),
				Bound: fmt.Sprintf("FOR VALUES WITH (MODULUS %d, REMAINDER %d)", partHashParts, r),
				Fill:  fillLines(0, partDays, hashKeep(partHashParts, r)),
			})
		}
		return "HASH (order_id)", ps
	case setSub:
		for _, y := range partYears {
			from := time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
			to := from.AddDate(1, 0, 0)
			year := Partition{
				Name:        fmt.Sprintf("order_lines_%d", y),
				Bound:       fmt.Sprintf("FOR VALUES FROM ('%s') TO ('%s')", from.Format("2006-01-02"), to.Format("2006-01-02")),
				PartitionBy: "HASH (order_id)",
			}
			for r := 0; r < partSubHash; r++ {
				year.Subs = append(year.Subs, Partition{
					Name:  fmt.Sprintf("order_lines_%d_hash_%d", y, r),
					Bound: fmt.Sprintf("FOR VALUES WITH (MODULUS %d, REMAINDER %d)", partSubHash, r),
					Fill:  fillLines(dayOf(from), dayOf(to), hashKeep(partSubHash, r)),
				})
			}
			ps = append(ps, year)
		}
		return "RANGE (order_date)", ps
	}
	return "", nil
}

// ---------------------------------------------------------------- the template

var partOrderCols = []string{"id", "order_number", "order_date", "status", "customer_id", "customer_name",
	"customer_city", "sales_channel", "total_amount"}

var partLineCols = []string{"id", "order_id", "order_date", "line_no", "product_group", "product_code",
	"product_name", "quantity", "unit_price", "discount_pct", "amount"}

// partSetInfo: what the set is, for COMMENT ON SCHEMA.
var partSetInfo = map[string]string{
	setPlain:   "Partitioning demo, set plain: orders and order_lines are not partitioned. The baseline to compare the other sets with. Same data as every other set.",
	setRange:   "Partitioning demo, set range: order_lines partitioned by RANGE on order_date, one partition per month (2024-2026, 36 partitions). orders is a normal table. Same data as every other set.",
	setList:    "Partitioning demo, set list: order_lines partitioned by LIST on product_group: Electronics, Books, Garden, Kitchen and Toys each have their own partition, the other groups (Sports, Office, Beauty) go to the DEFAULT partition. orders is a normal table. Same data as every other set.",
	setHash:    "Partitioning demo, set hash: order_lines partitioned by HASH on order_id, 8 partitions of about the same size. orders is a normal table. Same data as every other set.",
	setSub:     "Partitioning demo, set sub: order_lines partitioned by RANGE on order_date per year (2024, 2025, 2026), each year partitioned again by HASH on order_id (4 partitions): sub-partitioning. orders is a normal table. Same data as every other set.",
	setRWRange: "Partitioning demo, set rw_range (real world): orders and order_lines both partitioned by RANGE on order_date, one partition per month (2024-2026). The foreign key from order_lines to orders includes the partition key (order_id, order_date). Same data as every other set.",
}

func partitioning() *Template {
	t := &Template{
		Name: "Partitioning",
		Description: "Table partitioning demo: the same orders and order lines in six schemas, " +
			"not partitioned and partitioned by range, list, hash and sub-partitions.",
		MainSuffix: "plain",
		Schemas:    []string{setRange, setList, setHash, setSub, setRWRange},
		Values: func(n int) map[string]string {
			k := partOrders(n) / 2
			return map[string]string{
				"demo_order":      fmt.Sprint(k),
				"demo_order_date": partDates[orderDay(k, partOrders(n))],
			}
		},
	}
	for _, set := range partSets {
		s := schemaRef(set)
		orders := Table{
			Name: "orders", Schema: set, HasID: true,
			DDL: `id             bigint GENERATED BY DEFAULT AS IDENTITY,
    order_number   text NOT NULL,
    order_date     date NOT NULL,
    status         text NOT NULL CHECK (status IN ('new','paid','shipped','delivered','cancelled')),
    customer_id    integer NOT NULL,
    customer_name  text NOT NULL,
    customer_city  text NOT NULL,
    sales_channel  text NOT NULL,
    total_amount   numeric(12,2) NOT NULL,
    PRIMARY KEY (id)`,
			Cols: partOrderCols,
			Rows: partOrders,
			Row:  func(g *Gen, k int) []any { return partOrderRow(g.seed, g.N, k) },
		}
		lines := Table{
			Name: "order_lines", Schema: set,
			DDL: `id             bigint NOT NULL,
    order_id       bigint NOT NULL,
    order_date     date NOT NULL,
    line_no        smallint NOT NULL,
    product_group  text NOT NULL,
    product_code   text NOT NULL,
    product_name   text NOT NULL,
    quantity       integer NOT NULL CHECK (quantity > 0),
    unit_price     numeric(10,2) NOT NULL,
    discount_pct   numeric(4,1) NOT NULL DEFAULT 0,
    amount         numeric(12,2) NOT NULL,
    PRIMARY KEY (id)`,
			Indexes: []string{idxs(set, "order_lines", "order_id")},
			Cols:    partLineCols,
			Rows:    partLines,
			Row: func(g *Gen, k int) []any {
				o, j := partLineAt(k)
				return partLineRow(g.seed, g.N, o, j)
			},
		}
		lines.PartitionBy, lines.Partitions = linePartitions(set)
		// The primary key of a partitioned table must include its partition key.
		switch set {
		case setRange, setRWRange:
			lines.DDL = strings.Replace(lines.DDL, "PRIMARY KEY (id)", "PRIMARY KEY (id, order_date)", 1)
		case setList:
			lines.DDL = strings.Replace(lines.DDL, "PRIMARY KEY (id)", "PRIMARY KEY (id, product_group)", 1)
		case setHash:
			lines.DDL = strings.Replace(lines.DDL, "PRIMARY KEY (id)", "PRIMARY KEY (id, order_id)", 1)
		case setSub:
			lines.DDL = strings.Replace(lines.DDL, "PRIMARY KEY (id)", "PRIMARY KEY (id, order_date, order_id)", 1)
		}
		if set == setRWRange {
			orders.DDL = strings.Replace(orders.DDL, "PRIMARY KEY (id)", "PRIMARY KEY (id, order_date)", 1)
			orders.PartitionBy = "RANGE (order_date)"
			orders.Partitions = monthPartitions("orders", fillOrders)
			lines.FKs = []string{fks(set, "order_lines", "order_lines_order_fk", "order_id, order_date", set, "orders", "id, order_date", "")}
		} else {
			lines.FKs = []string{fks(set, "order_lines", "order_lines_order_fk", "order_id", set, "orders", "id", "")}
		}
		t.Tables = append(t.Tables, orders, lines)

		t.Comments = append(t.Comments,
			fmt.Sprintf("COMMENT ON SCHEMA %s IS '%s'", s, partSetInfo[set]))
		t.Views = append(t.Views, partViews(s)...)
	}
	return t
}

// partViews are the views of one set: the same names and the same SQL in every
// set, so a demo query never has to change, only the search_path.
func partViews(s string) []string {
	v := func(name, comment, sql string) []string {
		return []string{
			"CREATE VIEW " + s + "." + name + " AS\n" + strings.ReplaceAll(sql, "{set}", s),
			"COMMENT ON VIEW " + s + "." + name + " IS '" + strings.ReplaceAll(comment, "'", "''") + "'",
		}
	}
	var out []string
	out = append(out, v("data_fingerprint",
		"Row count, total amount and a fingerprint of all rows of orders and order_lines. The same in every set: proof that every set holds exactly the same data (it reads every row, so it takes a while on a big set).",
		`SELECT 'orders'::text AS table_name, count(*) AS row_count, sum(total_amount) AS total_amount,
       md5(sum(hashtextextended(o::text, 0))::text) AS fingerprint
FROM {set}.orders o
UNION ALL
SELECT 'order_lines', count(*), sum(amount), md5(sum(hashtextextended(l::text, 0))::text)
FROM {set}.order_lines l`)...)
	out = append(out, v("partitions",
		"The partitions of orders and order_lines in this set: parent, level, bounds, estimated rows (from the statistics) and size. Empty in the plain set.",
		`SELECT pt.parentrelid::regclass AS parent, pt.relid::regclass AS partition, pt.level, pt.isleaf AS is_leaf,
       pg_get_expr(c.relpartbound, c.oid) AS bounds,
       CASE WHEN pt.isleaf THEN c.reltuples::bigint END AS estimated_rows,
       pg_size_pretty(pg_relation_size(pt.relid)) AS size
FROM (VALUES ('{set}.orders'::regclass), ('{set}.order_lines'::regclass)) AS t(tbl)
CROSS JOIN LATERAL pg_partition_tree(t.tbl) AS pt
JOIN pg_class c ON c.oid = pt.relid
WHERE pt.level > 0
ORDER BY pt.parentrelid::regclass::text, pt.relid::regclass::text`)...)
	out = append(out, v("demo_01_one_order",
		"One order with its lines, found by order id only. Look at order_lines in EXPLAIN: plain uses the index on order_id once; hash (partition key order_id) prunes to 1 partition; sub prunes to 1 hash partition per year (3); range and list cannot prune on the id and visit the index of every partition, and rw_range does so for orders too (36 + 36). Partitioning is not free when the query does not use the partition key.",
		`SELECT o.id AS order_id, o.order_number, o.order_date, o.customer_name, o.status,
       l.line_no, l.product_group, l.product_name, l.quantity, l.unit_price, l.amount
FROM {set}.orders o
JOIN {set}.order_lines l ON l.order_id = o.id
WHERE o.id = {demo_order}
ORDER BY l.line_no`)...)
	out = append(out, v("demo_02_one_month",
		"Revenue per product group in March 2025. Look at order_lines in EXPLAIN: range and rw_range read 1 of the 36 partitions, sub reads only the 4 partitions of 2025; plain, list and hash read all order lines.",
		`SELECT product_group, count(*) AS lines, sum(amount) AS revenue
FROM {set}.order_lines
WHERE order_date >= DATE '2025-03-01' AND order_date < DATE '2025-04-01'
GROUP BY product_group
ORDER BY product_group`)...)
	out = append(out, v("demo_03_one_group",
		"Revenue per month of the product group Garden. Look at order_lines in EXPLAIN: list reads only the partition order_lines_garden; every other set reads all order lines. Try a group without its own partition (Sports, Office, Beauty): list then reads the DEFAULT partition order_lines_other.",
		`SELECT date_trunc('month', order_date)::date AS month, count(*) AS lines, sum(amount) AS revenue
FROM {set}.order_lines
WHERE product_group = 'Garden'
GROUP BY 1
ORDER BY 1`)...)
	out = append(out, v("demo_04_revenue_per_month",
		"Revenue per month over all order lines: no partition can be skipped, every set reads everything. With SET enable_partitionwise_aggregate = on, range and rw_range first aggregate every partition (a Partial Aggregate per month) and then combine the results.",
		`SELECT date_trunc('month', order_date)::date AS month, count(*) AS lines, sum(amount) AS revenue
FROM {set}.order_lines
GROUP BY 1
ORDER BY 1`)...)
	out = append(out, v("demo_05_revenue_single_month",
		"Revenue of May 2024: the query of demo_04_revenue_per_month with a WHERE on order_date. Look at order_lines in EXPLAIN: range and rw_range read only the partition of May 2024 (1 of 36), sub reads the 4 partitions of 2024; plain, list and hash read all order lines. (Watch out with BETWEEN '2024-05-01' AND '2024-06-01': it includes 1 June and so reads the June partition too.)",
		`SELECT date_trunc('month', order_date)::date AS month, count(*) AS lines, sum(amount) AS revenue
FROM {set}.order_lines
WHERE order_date >= DATE '2024-05-01' AND order_date < DATE '2024-06-01'
GROUP BY 1
ORDER BY 1`)...)
	out = append(out, v("demo_06_one_order_with_date",
		"The same order as demo_01_one_order, now also with its order date. Look at EXPLAIN: with the partition key in the query, range reads 1 partition of order_lines, sub 1 (its year and its hash), rw_range 1 of orders and 1 of order_lines. list still reads all 6: its partition key is product_group, not the date. Knowing the partition key brings back the pruning.",
		`SELECT o.id AS order_id, o.order_number, o.order_date, o.customer_name, o.status,
       l.line_no, l.product_group, l.product_name, l.quantity, l.unit_price, l.amount
FROM {set}.orders o
JOIN {set}.order_lines l ON l.order_id = o.id AND l.order_date = o.order_date
WHERE o.id = {demo_order} AND o.order_date = DATE '{demo_order_date}'
ORDER BY l.line_no`)...)
	return out
}
