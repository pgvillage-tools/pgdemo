package main

import (
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var fkSQL = regexp.MustCompile(`FOREIGN KEY \((\w+)\) REFERENCES \{s\}\.(\w+) \((\w+)\)`)

var _ = Describe("Nibble mini", func() {
	t := TemplateByName("Nibble mini")
	var rows map[string][][]any
	BeforeEach(func() { rows = generateRows(t, 1000, 7) })

	col := func(table, name string) int { return colIndex(findTable(t, table).Cols, name) }

	It("has 11 tables", func() {
		Expect(t.Tables).To(HaveLen(11))
	})

	It("only uses foreign key values that exist", func() {
		for _, tb := range t.Tables {
			for _, fk := range tb.FKs {
				m := fkSQL.FindStringSubmatch(fk)
				Expect(m).NotTo(BeNil(), fk)
				keys := map[any]bool{}
				for _, r := range rows[m[2]] {
					keys[r[col(m[2], m[3])]] = true
				}
				for _, r := range rows[tb.Name] {
					if v := r[col(tb.Name, m[1])]; v != nil {
						Expect(keys[v]).To(BeTrue(), "%s.%s = %v", tb.Name, m[1], v)
					}
				}
			}
		}
	})

	It("sends about 20% of the orders to another customer's address", func() {
		owner := col("addresses", "customer_id")
		other := 0
		for _, o := range rows["orders"] {
			address := rows["addresses"][o[col("orders", "delivery_address_id")].(int)-1]
			Expect(address[owner]).NotTo(BeNil(), "order %v to a company address", o[0])
			if address[owner] != o[col("orders", "customer_id")] {
				other++
			}
		}
		share := float64(other) / float64(len(rows["orders"]))
		Expect(share).To(BeNumerically("~", 0.20, 0.03))
	})

	It("ships to the order's delivery address and invoices the customer's own address", func() {
		for _, s := range rows["shipments"] {
			order := rows["orders"][s[col("shipments", "order_id")].(int)-1]
			Expect(s[col("shipments", "address_id")]).To(Equal(order[col("orders", "delivery_address_id")]))
		}
		for _, i := range rows["invoices"] {
			order := rows["orders"][i[col("invoices", "order_id")].(int)-1]
			address := rows["addresses"][i[col("invoices", "billing_address_id")].(int)-1]
			Expect(address[col("addresses", "customer_id")]).To(Equal(order[col("orders", "customer_id")]))
		}
	})

	It("has created_by on addresses as an employee id without a foreign key", func() {
		for _, fk := range findTable(t, "addresses").FKs {
			Expect(fk).NotTo(ContainSubstring("created_by"))
		}
		employees := len(rows["employees"])
		for _, a := range rows["addresses"] {
			Expect(a[col("addresses", "created_by")]).To(BeNumerically("<=", employees))
		}
		Expect(strings.Join(findTable(t, "addresses").Cols, ",")).NotTo(ContainSubstring("previous_address_id"))
	})
})
