package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// cliResult is what one run of the command line gives back.
type cliResult struct {
	code        int
	out, errOut string
}

func runCLI(args ...string) cliResult {
	var out, errOut bytes.Buffer
	code := cliMain(args, &out, &errOut)
	return cliResult{code, out.String(), errOut.String()}
}

// fakeDatabase replaces the database work of create (cliDB) for one spec.
type fakeDatabase struct {
	testErr error
	runErr  error
	got     *Options
}

func (f *fakeDatabase) use() {
	saved := cliDB
	DeferCleanup(func() { cliDB = saved })
	cliDB = cliBackend{
		test: func(ctx context.Context, c ConnSettings) (string, error) {
			if f.testErr != nil {
				return "", f.testErr
			}
			return "PostgreSQL 18.6 (fake)", nil
		},
		run: func(ctx context.Context, o Options, r RunReporter) error {
			f.got = &o
			r.Log("Created schema " + o.Schema)
			return f.runErr
		},
	}
}

// usePassfile writes a password file for one spec and points PGPASSFILE to it.
func usePassfile(content string, perm os.FileMode) {
	p := filepath.Join(GinkgoT().TempDir(), "pgpass")
	Expect(os.WriteFile(p, []byte(content), perm)).To(Succeed())
	Expect(os.Chmod(p, perm)).To(Succeed())
	GinkgoT().Setenv("PGPASSFILE", p)
}

var _ = Describe("Command line", func() {
	BeforeEach(func() {
		for _, v := range []string{"PGHOST", "PGPORT", "PGDATABASE", "PGUSER", "PGSSLMODE"} {
			GinkgoT().Setenv(v, "")
		}
	})

	DescribeTable("uses the command line with any argument, the window without",
		func(args []string, commandLine bool) {
			Expect(isCommandLine(args)).To(Equal(commandLine))
		},
		Entry("no arguments", []string{}, false),
		Entry("create", []string{"create"}, true),
		Entry("help", []string{"--help"}, true),
		Entry("options without a command", []string{"--template", "hr"}, true),
		Entry("an old macOS Finder argument", []string{"-psn_0_12345"}, true),
	)

	It("lists the templates with their command-line names", func() {
		r := runCLI("templates")
		Expect(r.code).To(Equal(exitOK))
		Expect(r.out).To(ContainSubstring("nibble-secure-history-de     Nibble secure history DE"))
		Expect(r.out).To(ContainSubstring("postgis-municipality         PostGIS municipality"))
	})

	DescribeTable("reads --size",
		func(s string, size int, ok bool) {
			n, err := parseSize(s)
			if ok {
				Expect(err).NotTo(HaveOccurred())
				Expect(n).To(Equal(size))
			} else {
				Expect(err).To(HaveOccurred())
			}
		},
		Entry(nil, "small", 100, true),
		Entry(nil, "Medium", 1000, true),
		Entry(nil, "LARGE", 10000, true),
		Entry(nil, "10_000_000", 10_000_000, true),
		Entry(nil, "0", 0, false),
		Entry(nil, "10000001", 0, false),
		Entry(nil, "huge", 0, false),
	)

	DescribeTable("stops with exit code 2 and a message on a wrong argument",
		func(want string, args ...string) {
			r := runCLI(args...)
			Expect(r.code).To(Equal(exitSetup))
			Expect(r.out).To(BeEmpty())
			Expect(r.errOut).To(ContainSubstring(want))
		},
		Entry("no template", "--template and --schema are required", "create", "--schema", "x"),
		Entry("unknown template", "unknown template", "create", "--template", "nope", "--schema", "x"),
		Entry("bad size", "--size must be", "create", "--template", "hr", "--schema", "x", "--size", "huge"),
		Entry("bad seed", "--seed must be", "create", "--template", "hr", "--schema", "x", "--seed", "-1"),
		Entry("capital in the schema name", "schema name", "create", "--template", "hr", "--schema", "Demo"),
		Entry("reserved schema name", "reserved", "create", "--template", "hr", "--schema", "pg_demo"),
		Entry("drop public", "refusing to drop", "create", "--template", "hr", "--schema", "public", "--drop"),
		Entry("unknown sslmode", "--sslmode", "create", "--template", "hr", "--schema", "x", "--sslmode", "maybe"),
		Entry("options without a command", "options come after a command", "--template", "hr"),
		Entry("unknown command", `unknown command "crate"`, "crate"),
	)

	Describe("--preview", func() {
		It("prints the SQL without a connection or password", func() {
			GinkgoT().Setenv("PGPASSFILE", "/does/not/exist")
			r := runCLI("create", "--template", "nibble-secure-history", "--schema", "nsh", "--preview", "--drop")
			Expect(r.code).To(Equal(exitOK))
			Expect(r.out).To(ContainSubstring(`DROP SCHEMA IF EXISTS "nsh" CASCADE;`))
			Expect(r.out).To(ContainSubstring(`CREATE TABLE "nsh".his_persons`))
		})
		It("says when a template needs PostGIS", func() {
			r := runCLI("create", "--template", "postgis-municipality", "--schema", "gis", "--preview")
			Expect(r.out).To(ContainSubstring("-- Needs the extension PostGIS (3.0 or newer)"))
			Expect(r.out).To(ContainSubstring("geom geometry(Polygon,28992) NOT NULL"))
			Expect(runCLI("create", "--template", "hr", "--schema", "x", "--preview").out).NotTo(ContainSubstring("extension"))
		})
	})

	Describe("create", func() {
		var db *fakeDatabase
		BeforeEach(func() {
			db = &fakeDatabase{}
			db.use()
			usePassfile("# lab\ndb1:5432:lab:robert:s3cr\\:et\n", 0o600)
		})
		args := []string{"create", "--host", "db1", "--database", "lab", "--user", "robert", "--template", "Nibble secure",
			"--schema", "nibble_secure", "--size", "large", "--seed", "42", "--drop", "--no-views"}

		It("passes the options and the password to the database code", func() {
			r := runCLI(args...)
			Expect(r.code).To(Equal(exitOK), r.out)
			o := db.got
			Expect(o.Conn.Password).To(Equal("s3cr:et"))
			Expect(o.Size).To(Equal(10000))
			Expect(o.Seed).To(Equal(uint64(42)))
			Expect(o.DropExisting).To(BeTrue())
			Expect(o.Views).To(BeFalse())
			Expect(o.Template.Name).To(Equal("Nibble secure"))
		})
		It("writes one line per step and never the password", func() {
			r := runCLI(args...)
			Expect(r.out).To(ContainSubstring("Connected: PostgreSQL 18.6 (fake)"))
			Expect(r.out).To(ContainSubstring("Size 10000, seed 42"))
			Expect(r.out).To(ContainSubstring("Exit code 0: done"))
			Expect(r.out).NotTo(ContainSubstring("s3cr"))
		})
		It("takes the connection from PGHOST and friends, and shows a random seed", func() {
			usePassfile("*:*:*:*:pw\n", 0o600)
			GinkgoT().Setenv("PGHOST", "db2")
			r := runCLI("create", "--template", "webshop", "--schema", "shop")
			Expect(r.code).To(Equal(exitOK))
			Expect(db.got.Conn.Host).To(Equal("db2"))
			Expect(db.got.Size).To(Equal(1000))
			Expect(r.out).To(ContainSubstring(fmt.Sprintf("seed %d", db.got.Seed)))
		})
	})

	Describe("create failures", func() {
		args := []string{"create", "--host", "db1", "--database", "lab", "--user", "robert", "--template", "hr", "--schema", "hr"}

		DescribeTable("the password file: exit code 2",
			func(content string, perm os.FileMode, want string) {
				(&fakeDatabase{}).use()
				if content == "" {
					GinkgoT().Setenv("PGPASSFILE", filepath.Join(GinkgoT().TempDir(), "missing"))
				} else {
					usePassfile(content, perm)
				}
				r := runCLI(args...)
				Expect(r.code).To(Equal(exitSetup))
				Expect(r.out).To(ContainSubstring(want))
			},
			Entry("missing", "", os.FileMode(0), "password file"),
			Entry("readable by others", "db1:5432:lab:robert:pw\n", os.FileMode(0o644), "chmod 600"),
			Entry("no line for the connection", "db1:5432:other:robert:pw\n", os.FileMode(0o600), "db1:5432/lab user robert"),
		)

		DescribeTable("the database",
			func(testErr, runErr error, code int, want string) {
				usePassfile("*:*:*:*:pw\n", 0o600)
				(&fakeDatabase{testErr: testErr, runErr: runErr}).use()
				r := runCLI(args...)
				Expect(r.code).To(Equal(code))
				Expect(r.out).To(ContainSubstring(want))
			},
			Entry("connection refused", errors.New("password authentication failed"), nil, exitSetup,
				"connection failed: password authentication failed"),
			Entry("schema exists", nil, fmt.Errorf(`schema "hr" already exists: tick "Drop existing schema" or choose another name`),
				exitFailed, "use --drop to replace it"),
			Entry("error while loading", nil, errors.New("loading employees: disk full"), exitFailed,
				"disk full; everything was rolled back"),
			Entry("interrupted", nil, context.Canceled, exitFailed, "stopped (interrupt)"),
			Entry("PostGIS missing", nil, &ExtensionError{"template PostGIS municipality needs PostGIS (3.0 or newer)"},
				exitSetup, "nothing was created"),
		)
	})

	It("prints help and the version", func() {
		Expect(runCLI("help").out).To(ContainSubstring("Exit codes"))
		Expect(strings.TrimSpace(runCLI("version").out)).To(Equal("pgdemo " + version))
	})
})
