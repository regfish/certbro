// Copyright 2026 regfish GmbH
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"os"
	"testing"
	"time"
)

// testNow is the pinned clock for this package's tests. It lies in the
// 200-day era, so fixtures with 199 days stay valid no matter when the
// tests run. Tests that cover another era set clock themselves via setClock.
var testNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func TestMain(m *testing.M) {
	clock = func() time.Time { return testNow }
	os.Exit(m.Run())
}

// setClock pins clock to now for one test and restores the package default afterwards.
func setClock(t *testing.T, now time.Time) {
	t.Helper()
	previous := clock
	clock = func() time.Time { return now }
	t.Cleanup(func() { clock = previous })
}
