// Copyright 2026 regfish GmbH
// SPDX-License-Identifier: Apache-2.0

package app

import "time"

// clock returns the current time for every date-dependent decision: validity
// limits and defaults, renewal planning and the timestamps stored in the
// managed state. Tests pin it, so they do not depend on the day they run.
// Wait loops and progress output keep using the wall clock.
var clock = func() time.Time { return time.Now().UTC() }
