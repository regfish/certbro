// Copyright 2026 regfish GmbH
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultPathUsesLinuxSystemDefault(t *testing.T) {
	t.Setenv("CERTBRO_STATE_FILE", "")

	got, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath() error = %v", err)
	}
	if got != DefaultStateFilePath {
		t.Fatalf("DefaultPath() = %q, want %q", got, DefaultStateFilePath)
	}
}

func TestDefaultPathPrefersEnvironmentOverride(t *testing.T) {
	t.Setenv("CERTBRO_STATE_FILE", "/tmp/custom-state.json")

	got, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath() error = %v", err)
	}
	if got != "/tmp/custom-state.json" {
		t.Fatalf("DefaultPath() = %q, want env override", got)
	}
}

func TestSaveAndLoadStorePreservesUserAgentMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	want := &Store{
		APIKey:            "secret",
		APIBaseURL:        "https://api.regfish.example",
		ContactEmail:      "ops@example.com",
		UserAgentInstance: "web-01",
	}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if got.APIKey != want.APIKey || got.APIBaseURL != want.APIBaseURL || got.ContactEmail != want.ContactEmail || got.UserAgentInstance != want.UserAgentInstance {
		t.Fatalf("loaded store = %#v, want %#v", *got, *want)
	}
}

func TestSaveLoadAndDiscoverManagedCertificates(t *testing.T) {
	root := t.TempDir()
	outputDir := filepath.Join(root, "example.com")

	want := ManagedCertificate{
		Name:       "example-com",
		CommonName: "example.com",
		Product:    "RapidSSL",
		OutputDir:  outputDir,
	}

	if err := SaveManagedCertificate(outputDir, want); err != nil {
		t.Fatalf("SaveManagedCertificate() error = %v", err)
	}

	got, err := LoadManagedCertificate(filepath.Join(outputDir, ManagedCertFileName))
	if err != nil {
		t.Fatalf("LoadManagedCertificate() error = %v", err)
	}
	if got.Name != want.Name || got.CommonName != want.CommonName || got.OutputDir != want.OutputDir {
		t.Fatalf("loaded certificate = %#v, want %#v", *got, want)
	}

	if err := os.MkdirAll(filepath.Join(outputDir, "live"), 0o755); err != nil {
		t.Fatalf("mkdir live: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "live", ManagedCertFileName), []byte("{}"), 0o644); err != nil {
		t.Fatalf("write ignored nested file: %v", err)
	}

	discovered, err := DiscoverManagedCertificates(root)
	if err != nil {
		t.Fatalf("DiscoverManagedCertificates() error = %v", err)
	}
	if len(discovered) != 1 {
		t.Fatalf("len(discovered) = %d, want 1", len(discovered))
	}
	if discovered[0].Name != want.Name {
		t.Fatalf("discovered[0].Name = %q, want %q", discovered[0].Name, want.Name)
	}
}

func TestLoadManagedCertificateAcceptsLegacyNumericOrganizationID(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ManagedCertFileName)
	raw := []byte(`{
  "name": "example-com",
  "common_name": "example.com",
  "product": "SecureSite",
  "organization_id": 42,
  "output_dir": "/tmp/example.com",
  "created_at": "2026-03-30T10:00:00Z",
  "updated_at": "2026-03-30T10:00:00Z"
}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	got, err := LoadManagedCertificate(path)
	if err != nil {
		t.Fatalf("LoadManagedCertificate() error = %v", err)
	}
	if got.OrganizationID != "42" {
		t.Fatalf("got.OrganizationID = %q, want legacy numeric id converted to string", got.OrganizationID)
	}
}

func TestValidityScheduleFollowsCABForumTimeline(t *testing.T) {
	tests := []struct {
		name                string
		now                 time.Time
		wantMaxValidityDays int
		wantDefaultDays     int
	}{
		{
			name:                "before certbro safety switch to 200 day era",
			now:                 time.Date(2026, 3, 13, 23, 59, 59, 0, time.UTC),
			wantMaxValidityDays: 398,
			wantDefaultDays:     397,
		},
		{
			name:                "200 day era starts one day early in certbro",
			now:                 time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC),
			wantMaxValidityDays: 200,
			wantDefaultDays:     199,
		},
		{
			name:                "last second of the 200 day era",
			now:                 time.Date(2027, 2, 14, 23, 59, 59, 0, time.UTC),
			wantMaxValidityDays: 200,
			wantDefaultDays:     199,
		},
		{
			name:                "99 day era starts with the regfish API cut-over",
			now:                 time.Date(2027, 2, 15, 0, 0, 0, 0, time.UTC),
			wantMaxValidityDays: 99,
			wantDefaultDays:     98,
		},
		{
			name:                "99 day era holds at the DigiCert cut-over",
			now:                 time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC),
			wantMaxValidityDays: 99,
			wantDefaultDays:     98,
		},
		{
			name:                "99 day era holds across the CA/B Forum 100 day date",
			now:                 time.Date(2027, 3, 15, 0, 0, 0, 0, time.UTC),
			wantMaxValidityDays: 99,
			wantDefaultDays:     98,
		},
		{
			name:                "47 day era starts one day early in certbro",
			now:                 time.Date(2029, 3, 14, 0, 0, 0, 0, time.UTC),
			wantMaxValidityDays: 47,
			wantDefaultDays:     46,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MaxValidityDaysAt(tc.now); got != tc.wantMaxValidityDays {
				t.Fatalf("MaxValidityDaysAt() = %d, want %d", got, tc.wantMaxValidityDays)
			}
			if got := DefaultValidityDaysAt(tc.now); got != tc.wantDefaultDays {
				t.Fatalf("DefaultValidityDaysAt() = %d, want %d", got, tc.wantDefaultDays)
			}
		})
	}
}

func TestApplyDefaultsUsesScheduleAwareValidity(t *testing.T) {
	var cert ManagedCertificate
	cert.ApplyDefaultsAt(time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC))

	if cert.ValidityDays != 98 {
		t.Fatalf("cert.ValidityDays = %d, want 98", cert.ValidityDays)
	}
}

func TestValidateValidityDaysAtRejectsValuesAboveCurrentLimit(t *testing.T) {
	err := ValidateValidityDaysAt(100, time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("ValidateValidityDaysAt() error = nil, want error")
	}
	if got := err.Error(); !strings.Contains(got, "must not exceed 99 days") {
		t.Fatalf("ValidateValidityDaysAt() error = %q, want limit error", got)
	}
}

// The regfish API rejects day-priced terms above 99 days from 2027-02-15 and
// DigiCert issues at most 99 days from 2027-03-01. certbro must not request
// more on any of these dates, neither for explicit values nor for stored ones.
func TestValidityAroundThe99DayCutOver(t *testing.T) {
	tests := []struct {
		name              string
		now               time.Time
		wantAccept199     bool
		wantAccept99      bool
		wantStored199     int
		wantStoredAdjust  bool
		wantStored99      int
		wantLimitDescribe string
	}{
		{
			name:              "2027-02-14 still in the 200 day era",
			now:               time.Date(2027, 2, 14, 12, 0, 0, 0, time.UTC),
			wantAccept199:     true,
			wantAccept99:      true,
			wantStored199:     199,
			wantStoredAdjust:  false,
			wantStored99:      99,
			wantLimitDescribe: "CA/B Forum limit effective 2026-03-15",
		},
		{
			name:              "2027-02-15 regfish API cut-over",
			now:               time.Date(2027, 2, 15, 0, 0, 0, 0, time.UTC),
			wantAccept199:     false,
			wantAccept99:      true,
			wantStored199:     98,
			wantStoredAdjust:  true,
			wantStored99:      99,
			wantLimitDescribe: "regfish API limit (DigiCert issues at most 99 days from 2027-03-01) effective 2027-02-15",
		},
		{
			name:              "2027-03-01 DigiCert cut-over",
			now:               time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC),
			wantAccept199:     false,
			wantAccept99:      true,
			wantStored199:     98,
			wantStoredAdjust:  true,
			wantStored99:      99,
			wantLimitDescribe: "regfish API limit (DigiCert issues at most 99 days from 2027-03-01) effective 2027-02-15",
		},
		{
			name:              "2027-03-14 former certbro switch date",
			now:               time.Date(2027, 3, 14, 0, 0, 0, 0, time.UTC),
			wantAccept199:     false,
			wantAccept99:      true,
			wantStored199:     98,
			wantStoredAdjust:  true,
			wantStored99:      99,
			wantLimitDescribe: "regfish API limit (DigiCert issues at most 99 days from 2027-03-01) effective 2027-02-15",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateValidityDaysAt(199, tc.now); (err == nil) != tc.wantAccept199 {
				t.Fatalf("ValidateValidityDaysAt(199) error = %v, want accepted = %t", err, tc.wantAccept199)
			}
			if err := ValidateValidityDaysAt(99, tc.now); (err == nil) != tc.wantAccept99 {
				t.Fatalf("ValidateValidityDaysAt(99) error = %v, want accepted = %t", err, tc.wantAccept99)
			}
			// 100 days is the CA/B Forum maximum from 2027-03-15, but DigiCert
			// issues at most 99 days from 2027-03-01, so certbro must never send it.
			if err := ValidateValidityDaysAt(100, tc.now); (err == nil) != tc.wantAccept199 {
				t.Fatalf("ValidateValidityDaysAt(100) error = %v, want accepted = %t", err, tc.wantAccept199)
			}
			if effective, adjusted, _ := NormalizeStoredValidityDaysAt(100, tc.now); adjusted != tc.wantStoredAdjust || (adjusted && effective != tc.wantStored199) {
				t.Fatalf("NormalizeStoredValidityDaysAt(100) = (%d, %t), want adjusted = %t", effective, adjusted, tc.wantStoredAdjust)
			}

			effective, adjusted, limit := NormalizeStoredValidityDaysAt(199, tc.now)
			if effective != tc.wantStored199 || adjusted != tc.wantStoredAdjust {
				t.Fatalf("NormalizeStoredValidityDaysAt(199) = (%d, %t), want (%d, %t)", effective, adjusted, tc.wantStored199, tc.wantStoredAdjust)
			}
			if got := limit.Describe(); got != tc.wantLimitDescribe {
				t.Fatalf("limit.Describe() = %q, want %q", got, tc.wantLimitDescribe)
			}
			if err := ValidateValidityDaysAt(effective, tc.now); err != nil {
				t.Fatalf("normalized validity %d is rejected: %v", effective, err)
			}

			effective, adjusted, _ = NormalizeStoredValidityDaysAt(99, tc.now)
			if effective != tc.wantStored99 || adjusted {
				t.Fatalf("NormalizeStoredValidityDaysAt(99) = (%d, %t), want (%d, false)", effective, adjusted, tc.wantStored99)
			}
		})
	}
}

func TestValidityScheduleNeverRaisesTheLimit(t *testing.T) {
	previous := MaxValidityDaysAt(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	for day := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC); day.Before(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); day = day.AddDate(0, 0, 1) {
		current := MaxValidityDaysAt(day)
		if current > previous {
			t.Fatalf("MaxValidityDaysAt(%s) = %d, rises above %d of the day before", day.Format("2006-01-02"), current, previous)
		}
		previous = current
	}
}

func TestValidateRenewalTimingRejectsImmediateRenewalLoopConfiguration(t *testing.T) {
	err := ValidateRenewalTiming(3, 7, 2)
	if err == nil {
		t.Fatal("ValidateRenewalTiming() error = nil, want error")
	}
	if got := err.Error(); !strings.Contains(got, "--renew-before-days") {
		t.Fatalf("ValidateRenewalTiming() error = %q, want renew-before-days error", got)
	}
}

func TestValidateRenewalTimingRejectsImmediateReissueLoopConfiguration(t *testing.T) {
	err := ValidateRenewalTiming(3, 2, 7)
	if err == nil {
		t.Fatal("ValidateRenewalTiming() error = nil, want error")
	}
	if got := err.Error(); !strings.Contains(got, "--reissue-lead-days") {
		t.Fatalf("ValidateRenewalTiming() error = %q, want reissue-lead-days error", got)
	}
}

func TestNormalizeStoredRenewalTimingAdjustsLegacyLeadDays(t *testing.T) {
	renewBeforeDays, reissueLeadDays, adjusted, err := NormalizeStoredRenewalTiming(3, 7, 7)
	if err != nil {
		t.Fatalf("NormalizeStoredRenewalTiming() error = %v", err)
	}
	if !adjusted {
		t.Fatal("adjusted = false, want true")
	}
	if renewBeforeDays != 2 || reissueLeadDays != 2 {
		t.Fatalf("effective lead days = %d/%d, want 2/2", renewBeforeDays, reissueLeadDays)
	}
}
