// Copyright 2026 regfish GmbH
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/regfish/certbro/internal/api"
	"github.com/regfish/certbro/internal/config"
	"github.com/regfish/certbro/internal/deploy"
)

const actionDiscardPending = "discard-pending"

// DiscardPending drops the pending order of each named managed certificate, so
// the next renew can order again. It only touches orders that cost nothing to
// drop: staged orders still waiting for completion in the regfish Console
// (cancelled through the API, never sent to the CA, not charged yet), orders
// that already ended as cancelled or rejected, and orders the API no longer
// knows. An order that reached the CA is refused: it may already be charged and
// is finished with a plain renew.
func (m *Manager) DiscardPending(ctx context.Context, names []string) ([]OperationResult, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("--discard-pending needs at least one --name")
	}
	for _, name := range names {
		if _, idx := m.Store.FindManagedCertificate(name); idx < 0 {
			return nil, fmt.Errorf("managed certificate %q not found", name)
		}
	}
	results := make([]OperationResult, 0, len(names))
	var errs []error
	for _, name := range names {
		managed, _ := m.Store.FindManagedCertificate(name)
		copied := *managed
		result, err := m.discardPendingOne(ctx, &copied)
		if err != nil {
			errs = append(errs, fmt.Errorf("discard pending order of %s: %w", copied.Name, err))
			continue
		}
		results = append(results, *result)
	}
	return results, errors.Join(errs...)
}

func (m *Manager) discardPendingOne(ctx context.Context, managed *config.ManagedCertificate) (*OperationResult, error) {
	managed.ApplyDefaultsAt(clock())
	if managed.PendingAction == "" {
		return nil, fmt.Errorf("no pending order is stored for %s", managed.Name)
	}

	pendingID := managed.CertificateID
	if meta, err := deploy.LoadPendingMetadata(managed.OutputDir); err == nil && meta.CertificateID != "" {
		pendingID = meta.CertificateID
	}

	var remote *api.TLSCertificate
	if pendingID != "" {
		cert, err := m.Client.GetCertificate(ctx, pendingID)
		switch {
		case err == nil:
			remote = cert
		case api.IsStatus(err, http.StatusNotFound):
			remote = nil
		default:
			return nil, err
		}
	}

	note := "pending order is no longer known to the regfish API"
	switch {
	case remote == nil:
	case failedCertificateStatus(remote.Status):
		note = fmt.Sprintf("pending order %s had already ended in status %s", remote.ID, remote.Status)
	case remote.ActionRequired && (remote.Reissue == nil || !isActiveReissue(remote.Reissue.Status)):
		m.progress().Stepf("%s: cancelling staged order %s in the regfish Console, it was not sent to the CA and not charged", managed.Name, remote.ID)
		if _, err := m.Client.CancelCertificate(ctx, remote.ID); err != nil {
			if api.IsStatus(err, http.StatusConflict) {
				return nil, fmt.Errorf("staged order %s could not be cancelled, it was probably completed in the meantime; run `certbro renew --name %s` to finish it: %w", remote.ID, managed.Name, err)
			}
			return nil, err
		}
		note = fmt.Sprintf("staged order %s cancelled", remote.ID)
	default:
		return nil, fmt.Errorf("pending order %s was already sent to the CA (status %s) and may be charged; finish it with `certbro renew --name %s` or cancel it in the regfish Console", remote.ID, remote.Status, managed.Name)
	}

	if err := m.restoreDeployedCertificate(ctx, managed, pendingID); err != nil {
		return nil, err
	}
	managed.PendingAction = ""
	managed.PendingStartedAt = nil
	if err := deploy.ClearPending(managed.OutputDir); err != nil {
		return nil, err
	}
	if err := m.persistManaged(*managed); err != nil {
		return nil, err
	}

	next := "the next renew places a new order"
	if managed.CertificateID != "" {
		next = fmt.Sprintf("the next renew renews certificate_id %s", managed.CertificateID)
	}
	m.progress().Stepf("%s: %s; %s", managed.Name, note, next)
	return &OperationResult{
		Name:          managed.Name,
		Action:        actionDiscardPending,
		Changed:       true,
		CertificateID: managed.CertificateID,
		Status:        managed.Status,
		Message:       note + "; " + next,
	}, nil
}

// restoreDeployedCertificate points the managed state back at the certificate
// that is deployed in the live directory, so the next renew renews it (and
// keeps its remaining validity as renewal bonus) instead of the discarded order.
func (m *Manager) restoreDeployedCertificate(ctx context.Context, managed *config.ManagedCertificate, pendingID string) error {
	liveID, err := deploy.LoadLiveCertificateID(managed.OutputDir)
	if err != nil {
		return err
	}
	if liveID != "" && liveID != pendingID {
		cert, err := m.Client.GetCertificate(ctx, liveID)
		switch {
		case err == nil:
			m.applyRemoteState(managed, cert)
			return nil
		case api.IsStatus(err, http.StatusNotFound):
		default:
			return err
		}
	}
	managed.CertificateID = ""
	managed.Status = ""
	managed.OrderState = ""
	managed.ValidFrom = nil
	managed.ValidUntil = nil
	managed.ContractValidUntil = nil
	return nil
}
