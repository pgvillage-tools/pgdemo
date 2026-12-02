package main

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The Ginkgo suite of pgdemo: go test ./... runs it, or ginkgo -v for the
// readable output. The specs are in package main, so they can reach the
// generators and templates directly. No database is needed.
func TestPgdemo(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "pgdemo")
}
