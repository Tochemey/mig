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

// Package lockmodel predicts the table locks a statement takes: which
// relations, in which mode, and held for how long.
//
// The mode alone is not the hazard. ACCESS EXCLUSIVE held for a catalog
// update is routine; ACCESS EXCLUSIVE held for a table rewrite is an outage.
// Every prediction therefore pairs a mode with a duration class.
//
// The prediction is offline: it reads the parse tree and nothing else, so a
// relation only the catalog knows about, such as a dependent view, an inbound
// foreign key or an index rebuilt by a rewrite, is not in it. The prediction
// is checked against a live server, lock by lock, in test/lockmatrix.
package lockmodel

// The option names Postgres attaches to a statement's parse tree. They are
// exported because the rule catalog reads the same trees: VACUUM FULL is the
// lock model's business and L010's alike.
const (
	OptionFull         = "full"
	OptionConcurrently = "concurrently"
)

const (
	// Instant is catalog-only work, held for microseconds.
	Instant DurationClass = iota + 1

	// Scan is one full read of the rows.
	Scan

	// Rewrite is a full copy of the table: O(rows) writes plus the disk for a
	// second copy.
	Rewrite

	// IndexBuild is O(rows log rows), and a concurrent build additionally
	// waits out every open transaction, twice.
	IndexBuild
)

// durationNames maps each class to its rendered form.
var durationNames = map[DurationClass]string{
	Instant:    "instant",
	Scan:       "scan",
	Rewrite:    "rewrite",
	IndexBuild: "index build",
}

// LockMode is a Postgres table-level lock mode. The numeric values follow the
// server's own lock levels, weakest to strongest, so ordering comparisons and
// LOCK TABLE's parse tree agree with it.
type LockMode int

const (
	// AccessShare is taken by SELECT.
	AccessShare LockMode = iota + 1

	// RowShare is taken by SELECT ... FOR UPDATE and its variants.
	RowShare

	// RowExclusive is taken by INSERT, UPDATE and DELETE.
	RowExclusive

	// ShareUpdateExclusive is taken by CREATE INDEX CONCURRENTLY, VALIDATE
	// CONSTRAINT and VACUUM. It blocks DDL and other maintenance, not traffic.
	ShareUpdateExclusive

	// Share is taken by CREATE INDEX without CONCURRENTLY.
	Share

	// ShareRowExclusive is taken by ADD FOREIGN KEY, on both tables.
	ShareRowExclusive

	// Exclusive is taken by REFRESH MATERIALIZED VIEW CONCURRENTLY.
	Exclusive

	// AccessExclusive is taken by most ALTER TABLE forms, DROP and TRUNCATE.
	AccessExclusive
)

// modeNames maps each mode to its pg_locks spelling. The human form is the
// same name without the Lock suffix, spaced at the case boundaries.
var modeNames = map[LockMode]string{
	AccessShare:          "AccessShareLock",
	RowShare:             "RowShareLock",
	RowExclusive:         "RowExclusiveLock",
	ShareUpdateExclusive: "ShareUpdateExclusiveLock",
	Share:                "ShareLock",
	ShareRowExclusive:    "ShareRowExclusiveLock",
	Exclusive:            "ExclusiveLock",
	AccessExclusive:      "AccessExclusiveLock",
}

// humanNames maps each mode to the spelling the SQL grammar and the
// documentation use.
var humanNames = map[LockMode]string{
	AccessShare:          "ACCESS SHARE",
	RowShare:             "ROW SHARE",
	RowExclusive:         "ROW EXCLUSIVE",
	ShareUpdateExclusive: "SHARE UPDATE EXCLUSIVE",
	Share:                "SHARE",
	ShareRowExclusive:    "SHARE ROW EXCLUSIVE",
	Exclusive:            "EXCLUSIVE",
	AccessExclusive:      "ACCESS EXCLUSIVE",
}

// String renders the mode as the SQL grammar spells it.
func (m LockMode) String() string {
	if name, ok := humanNames[m]; ok {
		return name
	}

	return "UNKNOWN"
}

// PgLocksName renders the mode as pg_locks spells it.
func (m LockMode) PgLocksName() string {
	return modeNames[m]
}

// ModeFromPgLocks reads a pg_locks mode spelling back into a mode.
func ModeFromPgLocks(name string) (LockMode, bool) {
	for mode, spelling := range modeNames {
		if spelling == name {
			return mode, true
		}
	}

	return 0, false
}

// BlocksReads reports whether holding the mode stops plain SELECT. Only
// ACCESS EXCLUSIVE conflicts with ACCESS SHARE.
func (m LockMode) BlocksReads() bool {
	return m == AccessExclusive
}

// BlocksWrites reports whether holding the mode stops INSERT, UPDATE and
// DELETE, which is every mode conflicting with ROW EXCLUSIVE.
func (m LockMode) BlocksWrites() bool {
	return m >= Share
}

// DurationClass says how long a lock is held, as a function of the table
// rather than of the moment.
type DurationClass int

// String renders the duration class.
func (d DurationClass) String() string {
	if name, ok := durationNames[d]; ok {
		return name
	}

	return "unknown"
}

// Relation names a table, index, view or materialised view. Schema is empty
// when the statement did not qualify the name, in which case the server
// resolves it through the search path.
type Relation struct {
	Schema string
	Name   string
}

// String renders the name, schema-qualified when the statement was.
func (r Relation) String() string {
	if r.Schema == "" {
		return r.Name
	}

	return r.Schema + "." + r.Name
}

// LockEffect is one lock the statement takes.
type LockEffect struct {
	Relation Relation
	Mode     LockMode
	Duration DurationClass

	// Implicit marks a lock the statement's author did not spell out, such as
	// the referenced side of a foreign key.
	Implicit bool

	// Reason says why the lock is taken and why it lasts as long as it does.
	Reason string
}

// BlockProfile says what traffic the statement stops while its locks are held.
type BlockProfile struct {
	Reads  bool
	Writes bool
}

// Analysis is the predicted locking behaviour of one statement.
type Analysis struct {
	Effects []LockEffect

	// NoTx reports a statement the server refuses inside a transaction block,
	// which is what forces a migration step to run with notx.
	NoTx bool
}

// Blocks folds the effects into what the statement blocks.
func (a Analysis) Blocks() BlockProfile {
	profile := BlockProfile{}

	for _, effect := range a.Effects {
		profile.Reads = profile.Reads || effect.Mode.BlocksReads()
		profile.Writes = profile.Writes || effect.Mode.BlocksWrites()
	}

	return profile
}
