// BSD 3-Clause License
//
// Copyright (c) 2026 Arsene Tochemey Gandote
//
// Redistribution and use in source and binary forms, with or without
// modification, are permitted provided that the following conditions are met:
//
// 1. Redistributions of source code must retain the above copyright notice, this
//    list of conditions and the following disclaimer.
//
// 2. Redistributions in binary form must reproduce the above copyright notice,
//    this list of conditions and the following disclaimer in the documentation
//    and/or other materials provided with the distribution.
//
// 3. Neither the name of the copyright holder nor the names of its
//    contributors may be used to endorse or promote products derived from
//    this software without specific prior written permission.
//
// THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
// AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
// IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
// DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
// FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
// DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
// SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
// CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
// OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
// OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
//

// Package harness provides the Postgres and process control the recovery tests
// are built on.
//
// It runs one container per test package and isolates tests by cloning a
// seeded template database. The migrator under test runs as a real child
// process, since SIGKILL cannot be observed in-process, and every restart
// waits for the killed child's server-side backend to disappear first. See
// [Harness.WaitBackendsGone].
//
// It uses process groups and Unix signals, so it runs on Unix-like systems
// only.
package harness

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver, per the design's stack
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

// DefaultImage pins the Postgres major version. Recovery behaviour for
// concurrently-built indexes is version-sensitive, so it is pinned rather than
// floating; use [WithImage] to run against another major.
const DefaultImage = "postgres:18-alpine"

// EnvImage overrides the image for a whole run, so the same suite can be run
// against a second major without editing anything. A version-sensitive
// behaviour that only holds on one of them is a bug either way, and finding it
// requires running the matrices on both.
const EnvImage = "MIG_PG_IMAGE"

// checkIntervalSince is the first major with client_connection_check_interval.
// An older server refuses to start on an unknown setting, so the harness only
// asks for it where it exists.
const checkIntervalSince = 14

const (
	// adminDatabase is the maintenance database. Creating, cloning and dropping
	// a database requires a connection to a different database.
	adminDatabase = "postgres"

	pgRole     = "mig"
	pgPassword = "mig"

	// maintenanceConns caps the maintenance pool, which only runs catalog
	// queries and DDL against pg_database.
	maintenanceConns = 4
)

// Harness owns one Postgres container and the databases created inside it.
type Harness struct {
	container *tcpostgres.PostgresContainer
	base      *url.URL
	admin     *sql.DB
	binDir    string
	major     int
	seq       atomic.Uint64
}

type config struct {
	image string
}

// Option configures [New].
type Option func(*config)

// WithImage overrides the Postgres image.
func WithImage(image string) Option {
	return func(c *config) {
		c.image = image
	}
}

// serverCommand builds the server's command line for an image. The settings
// that hold everywhere come first; the ones a major may not have are added
// once the tag says it does.
func serverCommand(image string) []string {
	command := []string{"postgres",
		// Durability is worthless in a container that is discarded after
		// the package, and expensive when seeding millions of rows.
		"-c", "fsync=off",
		"-c", "full_page_writes=off",
		"-c", "synchronous_commit=off",
		"-c", "max_connections=200",
	}

	if imageMajor(image) >= checkIntervalSince {
		// Without this, a backend only notices its client died when it next
		// writes to the socket. A backend blocked in a long CREATE INDEX
		// CONCURRENTLY would outlive the kill and finish the index.
		command = append(command, "-c", "client_connection_check_interval=100ms")
	}

	return command
}

// imageMajor reads the Postgres major out of an image tag, as in
// "postgres:14-alpine". An image whose tag says nothing about the version is
// taken to be current, since that is what a custom build normally is.
func imageMajor(image string) int {
	_, tag, ok := strings.Cut(image, ":")
	if !ok {
		return math.MaxInt
	}

	digits := tag
	if index := strings.IndexFunc(tag, func(r rune) bool { return r < '0' || r > '9' }); index >= 0 {
		digits = tag[:index]
	}

	major, err := strconv.Atoi(digits)
	if err != nil {
		return math.MaxInt
	}

	return major
}

// New starts a Postgres container and opens the maintenance connection.
//
// One container serves a whole test package; per-test isolation comes from
// [Harness.Clone].
func New(ctx context.Context, opts ...Option) (*Harness, error) {
	cfg := config{image: envOr(EnvImage, DefaultImage)}

	for _, o := range opts {
		o(&cfg)
	}

	container, err := tcpostgres.Run(ctx, cfg.image,
		tcpostgres.WithDatabase(adminDatabase),
		tcpostgres.WithUsername(pgRole),
		tcpostgres.WithPassword(pgPassword),
		testcontainers.WithCmd(serverCommand(cfg.image)...),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		return nil, fmt.Errorf("start postgres %q: %w", cfg.image, err)
	}

	h := &Harness{container: container}

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, h.abort(ctx, fmt.Errorf("container connection string: %w", err))
	}

	base, err := url.Parse(dsn)
	if err != nil {
		return nil, h.abort(ctx, fmt.Errorf("parse dsn %q: %w", dsn, err))
	}

	h.base = base

	admin, err := sql.Open("pgx", h.DSN(adminDatabase))
	if err != nil {
		return nil, h.abort(ctx, fmt.Errorf("open maintenance connection: %w", err))
	}

	admin.SetMaxOpenConns(maintenanceConns)
	h.admin = admin

	if err := admin.PingContext(ctx); err != nil {
		return nil, h.abort(ctx, fmt.Errorf("ping maintenance connection: %w", err))
	}

	// The server's own account of its version, rather than the image tag's.
	// Statements the harness itself runs are conditioned on it.
	var version int

	if err := admin.QueryRowContext(ctx, "SHOW server_version_num").Scan(&version); err != nil {
		return nil, h.abort(ctx, fmt.Errorf("read server version: %w", err))
	}

	h.major = version / 10000

	return h, nil
}

// Major is the Postgres major the container runs, for a test whose
// expectations depend on it.
func (h *Harness) Major() int {
	return h.major
}

// DSN returns the connection string for a database inside the container.
func (h *Harness) DSN(database string) string {
	u := *h.base
	u.Path = "/" + database

	return u.String()
}

// Endpoint is the host:port the container listens on, for a test that puts
// something of its own between the runner and Postgres.
func (h *Harness) Endpoint() string {
	return h.base.Host
}

// Admin returns the maintenance connection, for inspecting the cluster rather
// than a single database.
func (h *Harness) Admin() *sql.DB {
	return h.admin
}

// Open connects to a database inside the container. The caller closes the pool,
// and must do so before that database can be used as a clone template.
func (h *Harness) Open(ctx context.Context, database string) (*sql.DB, error) {
	db, err := sql.Open("pgx", h.DSN(database))
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", database, err)
	}

	if err := db.PingContext(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("ping %q: %w", database, err), db.Close())
	}

	return db, nil
}

// Close shuts the maintenance connection and terminates the container.
func (h *Harness) Close(ctx context.Context) error {
	if h.admin != nil {
		if err := h.admin.Close(); err != nil {
			return errors.Join(
				fmt.Errorf("close maintenance connection: %w", err),
				h.container.Terminate(ctx))
		}
	}

	if err := h.container.Terminate(ctx); err != nil {
		return fmt.Errorf("terminate container: %w", err)
	}

	return nil
}

// abort tears the harness down after a failed [New] and returns cause.
func (h *Harness) abort(ctx context.Context, cause error) error {
	if err := h.Close(ctx); err != nil {
		return fmt.Errorf("%w (cleanup also failed: %w)", cause, err)
	}

	return cause
}

// envOr reads name, falling back when it is unset.
func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}

	return fallback
}

// quoteIdent quotes a SQL identifier. Postgres does not accept bind parameters
// where an identifier is expected, so database names in DDL are interpolated.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
