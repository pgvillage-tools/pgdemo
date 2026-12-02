package main

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// bsnValid: the Dutch 11-check, 9 x d1 + 8 x d2 + ... + 2 x d8 - 1 x d9 divisible by 11.
func bsnValid(bsn string) bool {
	if len(bsn) != 9 {
		return false
	}
	sum := 0
	for i, c := range bsn {
		if c < '0' || c > '9' {
			return false
		}
		w := 9 - i
		if i == 8 {
			w = -1
		}
		sum += w * int(c-'0')
	}
	return sum%11 == 0
}

// ibanValid: the ISO 13616 check, the first four characters moved to the end,
// letters as numbers (A = 10), the whole number mod 97 must be 1.
func ibanValid(iban string) bool {
	if len(iban) < 15 {
		return false
	}
	mod := 0
	for _, c := range iban[4:] + iban[:4] {
		switch {
		case c >= 'A' && c <= 'Z':
			mod = (mod*100 + int(c-'A') + 10) % 97
		case c >= '0' && c <= '9':
			mod = (mod*10 + int(c-'0')) % 97
		default:
			return false
		}
	}
	return mod == 1
}

var _ = Describe("Generators", func() {
	Describe("EmployeeCode", func() {
		It("has the format AAA-NNNN-A-NN", func() {
			for _, i := range []int{1, 2, 3, 999, 1_000_000} {
				Expect(EmployeeCode(i)).To(MatchRegexp(`^[A-Z]{3}-[0-9]{4}-[A-Z]-[0-9]{2}$`))
			}
		})
		It("is the same for the same employee", func() {
			Expect(EmployeeCode(42)).To(Equal(EmployeeCode(42)))
			Expect(EmployeeCode(1)).To(Equal("ADY-0977-C-90"))
		})
		It("never gives two employees the same code", func() {
			// fill the set first and check its size once: HaveKey inside the loop
			// walks all keys every time and makes this spec take minutes
			const n = 200_000
			seen := make(map[string]bool, n)
			for i := 1; i <= n; i++ {
				seen[EmployeeCode(i)] = true
			}
			Expect(seen).To(HaveLen(n))
		})
	})

	Describe("BSN (national ID, NL)", func() {
		var g *Gen
		BeforeEach(func() { g = NewGen(1000, 42) })

		It("passes the 11-check", func() {
			for i := 1; i <= 10_000; i++ {
				Expect(bsnValid(g.NatID(i))).To(BeTrue(), "BSN %d: %s", i, g.NatID(i))
			}
		})
		It("is unique", func() {
			const n = 10_000
			seen := make(map[string]bool, n)
			for i := 1; i <= n; i++ {
				seen[g.NatID(i)] = true
			}
			Expect(seen).To(HaveLen(n))
		})
	})

	DescribeTable("IBAN",
		func(loc, country string, length int) {
			g := NewGen(1000, 7)
			g.loc = loc
			for i := 0; i < 1_000; i++ {
				iban := g.IBAN()
				Expect(iban).To(HavePrefix(country))
				Expect(iban).To(HaveLen(length))
				Expect(ibanValid(iban)).To(BeTrue(), "IBAN %s", iban)
			}
		},
		Entry("NL", "", "NL", 18),
		Entry("BE", "BE", "BE", 16),
		Entry("DE", "DE", "DE", 22),
		Entry("UK", "UK", "GB", 22),
	)

	It("the checks themselves reject a wrong IBAN or BSN", func() {
		Expect(ibanValid("NL91ABNA0417164300")).To(BeTrue()) // the well-known example IBAN
		Expect(ibanValid("NL91ABNA0417164301")).To(BeFalse())
		Expect(bsnValid("111222333")).To(BeTrue())
		Expect(bsnValid("111222334")).To(BeFalse())
	})
})
