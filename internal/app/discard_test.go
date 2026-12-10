// Copyright 2026 regfish GmbH
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/regfish/certbro/internal/api"
	"github.com/regfish/certbro/internal/config"
	"github.com/regfish/certbro/internal/deploy"
	"github.com/regfish/certbro/internal/testutil"
)

type discardFixture struct {
	pendingStatus   string
	actionRequired  bool
	pendingNotFound bool
	cancelStatus    int
	cancelCalls     int
}

func (f *discardFixture) handler(t *testing.T) http.Handler {
	liveUntil := time.Date(2027, 3, 10, 0, 0, 0, 0, time.UTC)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tls/certificate/OVPENDING":
			if f.pendingNotFound {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"success": false, "message": "TLS certificate not found"}`))
				return
			}
			body, _ := json.Marshal(map[string]any{
				"success": true,
				"response": map[string]any{
					"id":              "OVPENDING",
					"status":          f.pendingStatus,
					"common_name":     "example.com",
					"product":         "SecureSite",
					"action_required": f.actionRequired,
					"validity_days":   199,
				},
			})
			_, _ = w.Write(body)
		case r.Method == http.MethodPost && r.URL.Path == "/tls/certificate/OVPENDING/cancel":
			f.cancelCalls++
			if f.cancelStatus != 0 && f.cancelStatus != http.StatusOK {
				w.WriteHeader(f.cancelStatus)
				_, _ = w.Write([]byte(`{"success": false, "message": "The staged TLS certificate order was completed in the meantime and can no longer be discarded"}`))
				return
			}
			_, _ = w.Write([]byte(`{"success": true, "response": {"id": "OVPENDING", "status": "order_cancelled", "common_name": "example.com", "product": "SecureSite"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/tls/certificate/LIVECERT":
			_, _ = w.Write([]byte(`{"success": true, "response": {"id": "LIVECERT", "status": "issued", "common_name": "example.com", "product": "SecureSite", "validity_days": 199, "valid_until": "` + liveUntil.Format(time.RFC3339) + `", "contract_valid_until": "` + liveUntil.Format(time.RFC3339) + `"}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})
}

// setupDiscard prepares a managed certificate with a deployed LIVECERT and a
// pending renewal order OVPENDING, as certbro leaves it after staging an OV renewal.
func setupDiscard(t *testing.T, f *discardFixture) (*Manager, string) {
	t.Helper()
	setClock(t, time.Date(2027, 2, 16, 6, 0, 0, 0, time.UTC))

	server, err := testutil.NewLocalServer(f.handler(t))
	if err != nil {
		t.Fatalf("NewLocalServer() error = %v", err)
	}
	t.Cleanup(server.Close)
	client, err := api.NewClient("secret", server.URL, "certbro/test")
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	client.HTTPClient = server.Client()

	root := t.TempDir()
	outputDir := filepath.Join(root, "example.com")
	if err := os.MkdirAll(filepath.Join(outputDir, "live"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "live", "metadata.json"), []byte(`{"certificate_id": "LIVECERT"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := deploy.WritePending(outputDir, deploy.PendingMaterial{
		PrivateKeyPEM: []byte("test-key"),
		CSRPEM:        []byte("test-csr"),
		Metadata: deploy.PendingMetadata{
			Action:                "renew",
			CertificateID:         "OVPENDING",
			CommonName:            "example.com",
			Product:               "SecureSite",
			RequestedAt:           clock(),
			RequestedValidityDays: 199,
			ActionRequired:        true,
		},
	}); err != nil {
		t.Fatalf("WritePending() error = %v", err)
	}

	started := clock()
	store := &config.Store{Version: config.CurrentVersion}
	store.UpsertManagedCertificate(config.ManagedCertificate{
		Name:             "example-com",
		CommonName:       "example.com",
		Product:          "SecureSite",
		OutputDir:        outputDir,
		CertificateID:    "OVPENDING",
		Status:           "pending",
		PendingAction:    "renew",
		PendingStartedAt: &started,
		ValidityDays:     199,
	})
	manager := NewManager(client, store, filepath.Join(root, "state.json"))
	manager.Progress = &recordingProgressReporter{}
	return manager, outputDir
}

func TestDiscardPendingCancelsStagedOrderAndRestoresDeployedCertificate(t *testing.T) {
	f := &discardFixture{pendingStatus: "pending", actionRequired: true}
	manager, outputDir := setupDiscard(t, f)

	results, err := manager.DiscardPending(context.Background(), []string{"example-com"})
	if err != nil {
		t.Fatalf("DiscardPending() error = %v", err)
	}
	if f.cancelCalls != 1 {
		t.Fatalf("cancel calls = %d, want 1", f.cancelCalls)
	}
	if len(results) != 1 || results[0].Action != actionDiscardPending || !results[0].Changed {
		t.Fatalf("results = %+v, want one changed discard-pending result", results)
	}
	if !strings.Contains(results[0].Message, "renews certificate_id LIVECERT") {
		t.Fatalf("message = %q, want the restored certificate named", results[0].Message)
	}

	managed, _ := manager.Store.FindManagedCertificate("example-com")
	if managed.PendingAction != "" || managed.PendingStartedAt != nil {
		t.Fatalf("pending state kept: action=%q started=%v", managed.PendingAction, managed.PendingStartedAt)
	}
	if managed.CertificateID != "LIVECERT" || managed.Status != "issued" || managed.ValidUntil == nil {
		t.Fatalf("managed = %+v, want LIVECERT restored with its validity", managed)
	}
	if _, err := os.Stat(filepath.Join(outputDir, "pending")); !os.IsNotExist(err) {
		t.Fatalf("pending dir still present: %v", err)
	}
	// The next renewal plans a regular renewal of LIVECERT, not the dropped order.
	if action := planRenewal(clock(), *managed, &api.TLSCertificate{ID: "LIVECERT", Status: "issued", ValidUntil: managed.ValidUntil, ContractValidUntil: managed.ContractValidUntil}, false); action == renewalCompletePending {
		t.Fatalf("planRenewal() = %q after discard, want no pending completion", action)
	}
}

func TestDiscardPendingDropsOrderThatAlreadyEnded(t *testing.T) {
	f := &discardFixture{pendingStatus: "order_cancelled"}
	manager, _ := setupDiscard(t, f)

	if _, err := manager.DiscardPending(context.Background(), []string{"example-com"}); err != nil {
		t.Fatalf("DiscardPending() error = %v", err)
	}
	if f.cancelCalls != 0 {
		t.Fatalf("cancel calls = %d, want 0 for an order that already ended", f.cancelCalls)
	}
	managed, _ := manager.Store.FindManagedCertificate("example-com")
	if managed.PendingAction != "" || managed.CertificateID != "LIVECERT" {
		t.Fatalf("managed = %+v, want pending dropped and LIVECERT restored", managed)
	}
}

func TestDiscardPendingDropsOrderUnknownToTheAPI(t *testing.T) {
	f := &discardFixture{pendingNotFound: true}
	manager, _ := setupDiscard(t, f)

	if _, err := manager.DiscardPending(context.Background(), []string{"example-com"}); err != nil {
		t.Fatalf("DiscardPending() error = %v", err)
	}
	managed, _ := manager.Store.FindManagedCertificate("example-com")
	if managed.PendingAction != "" || managed.CertificateID != "LIVECERT" {
		t.Fatalf("managed = %+v, want pending dropped and LIVECERT restored", managed)
	}
}

func TestDiscardPendingRefusesOrderAlreadySentToTheCA(t *testing.T) {
	f := &discardFixture{pendingStatus: "pending", actionRequired: false}
	manager, outputDir := setupDiscard(t, f)

	_, err := manager.DiscardPending(context.Background(), []string{"example-com"})
	if err == nil || !strings.Contains(err.Error(), "already sent to the CA") {
		t.Fatalf("DiscardPending() error = %v, want refusal for an order at the CA", err)
	}
	if f.cancelCalls != 0 {
		t.Fatalf("cancel calls = %d, want 0", f.cancelCalls)
	}
	managed, _ := manager.Store.FindManagedCertificate("example-com")
	if managed.PendingAction == "" || managed.CertificateID != "OVPENDING" {
		t.Fatalf("managed = %+v, want the pending order kept", managed)
	}
	if _, err := os.Stat(filepath.Join(outputDir, "pending")); err != nil {
		t.Fatalf("pending dir removed: %v", err)
	}
}

func TestDiscardPendingReportsOrderCompletedInTheMeantime(t *testing.T) {
	f := &discardFixture{pendingStatus: "pending", actionRequired: true, cancelStatus: http.StatusConflict}
	manager, _ := setupDiscard(t, f)

	_, err := manager.DiscardPending(context.Background(), []string{"example-com"})
	if err == nil || !strings.Contains(err.Error(), "completed in the meantime") {
		t.Fatalf("DiscardPending() error = %v, want the completed-meanwhile hint", err)
	}
	managed, _ := manager.Store.FindManagedCertificate("example-com")
	if managed.PendingAction == "" {
		t.Fatal("pending order dropped although the cancellation failed")
	}
}

func TestDiscardPendingNeedsAPendingOrder(t *testing.T) {
	f := &discardFixture{}
	manager, _ := setupDiscard(t, f)
	managed, _ := manager.Store.FindManagedCertificate("example-com")
	managed.PendingAction = ""

	if _, err := manager.DiscardPending(context.Background(), []string{"example-com"}); err == nil {
		t.Fatal("DiscardPending() error = nil, want error without pending order")
	}
	if _, err := manager.DiscardPending(context.Background(), nil); err == nil {
		t.Fatal("DiscardPending(nil) error = nil, want error without --name")
	}
}

func TestRenewPointsToDiscardWhenPendingOrderEnded(t *testing.T) {
	f := &discardFixture{pendingStatus: "order_cancelled"}
	manager, _ := setupDiscard(t, f)
	managed, _ := manager.Store.FindManagedCertificate("example-com")
	copied := *managed

	_, err := manager.renewOne(context.Background(), &copied, false, 0, time.Minute, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "--discard-pending") {
		t.Fatalf("renewOne() error = %v, want a hint to --discard-pending", err)
	}
}

func TestRunRenewValidatesDiscardPendingFlags(t *testing.T) {
	app := &App{}
	store := &config.Store{Version: config.CurrentVersion}
	root := rootOptions{StateFile: filepath.Join(t.TempDir(), "state.json")}

	for _, args := range [][]string{
		{"--discard-pending"},
		{"--discard-pending", "--name", "example-com", "--force"},
		{"--discard-pending", "--name", "example-com", "--validity-days", "90"},
	} {
		if err := app.runRenew(context.Background(), args, root, store); err == nil || !strings.Contains(err.Error(), "--discard-pending") {
			t.Fatalf("runRenew(%v) error = %v, want a --discard-pending usage error", args, err)
		}
	}
}
