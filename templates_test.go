package main

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// ddlColumns returns the column names of a table's DDL, in order (constraint
// lines such as CHECK and UNIQUE skipped).
func ddlColumns(ddl string) []string {
	var cols []string
	for _, line := range strings.Split(ddl, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "CHECK", "UNIQUE", "PRIMARY", "FOREIGN", "CONSTRAINT":
			continue
		}
		cols = append(cols, f[0])
	}
	return cols
}

func totalRows(t *Template, size int) int {
	total := 0
	for _, tb := range t.Tables {
		total += tb.Rows(size)
	}
	return total
}

var _ = Describe("Templates", func() {
	It("has 20 templates with unique command-line names", func() {
		Expect(Templates).To(HaveLen(20))
		seen := map[string]bool{}
		for _, t := range Templates {
			key := templateKey(t.Name)
			Expect(seen).NotTo(HaveKey(key))
			seen[key] = true
			Expect(findTemplate(key)).To(BeIdenticalTo(t))
		}
	})

	It("finds a template by name or command-line name, not case sensitive", func() {
		Expect(findTemplate("nibble-secure-history-de").Name).To(Equal("Nibble secure history DE"))
		Expect(findTemplate("Nibble Mini").Name).To(Equal("Nibble mini"))
		Expect(findTemplate("postgis_municipality").Name).To(Equal("PostGIS municipality"))
		Expect(findTemplate("no such template")).To(BeNil())
	})

	It("gives every table the columns its DDL declares", func() {
		for _, t := range Templates {
			g := NewGen(100, 42)
			g.loc = t.Locale
			for _, tb := range t.Tables {
				Expect(ddlColumns(tb.DDL)).To(Equal(tb.Cols), "%s: %s", t.Name, tb.Name)
				for k := 1; k <= tb.Rows(100); k++ {
					Expect(tb.Row(g, k)).To(HaveLen(len(tb.Cols)), "%s: %s row %d", t.Name, tb.Name, k)
				}
			}
		}
	})

	It("has employee_code in every employees table", func() {
		n := 0
		for _, t := range Templates {
			for _, tb := range t.Tables {
				if tb.Name == "employees" {
					Expect(tb.Cols).To(ContainElement("employee_code"), t.Name)
					n++
				}
			}
		}
		Expect(n).To(Equal(15))
	})

	// The totals of the README table "Sizes and row counts", at Medium (1,000).
	DescribeTable("row counts at Medium",
		func(name string, rows int) {
			Expect(totalRows(TemplateByName(name), 1000)).To(Equal(rows))
		},
		Entry(nil, "Webshop", 13_510),
		Entry(nil, "HR", 3_108),
		Entry(nil, "Library", 3_700),
		Entry(nil, "School", 5_150),
		Entry(nil, "Nibble", 47_645),
		Entry(nil, "Nibble mini", 20_770),
		Entry(nil, "Nibble secure", 52_645),
		Entry(nil, "Nibble secure history", 60_818),
		Entry(nil, "Nibble enterprise", 142_415),
		Entry(nil, "PostGIS municipality", 7_136),
		Entry(nil, "Partitioning", 360_000),
	)

	It("gives the country versions the same row counts as the Dutch template", func() {
		for _, t := range Templates {
			if t.Locale == "" {
				continue
			}
			dutch := TemplateByName(strings.TrimSuffix(t.Name, " "+t.Locale))
			Expect(totalRows(t, 1000)).To(Equal(totalRows(dutch, 1000)), t.Name)
		}
	})

	It("gives the same data for the same seed", func() {
		t := TemplateByName("Nibble mini")
		a, b := NewGen(1000, 7), NewGen(1000, 7)
		for _, tb := range t.Tables {
			for k := 1; k <= tb.Rows(1000); k++ {
				Expect(tb.Row(a, k)).To(Equal(tb.Row(b, k)), "%s row %d", tb.Name, k)
			}
		}
	})
})
