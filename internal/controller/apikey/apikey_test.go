/*
Copyright 2023 The Crossplane Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package apikey

import (
	"context"
	"errors"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	apikeyv1beta1 "github.com/rossigee/provider-btcpay/apis/apikey/v1beta1"
	"github.com/rossigee/provider-btcpay/internal/clients"
)

func TestObserve(t *testing.T) {
	ctx := context.Background()
	keyID := "key-id-1"

	cases := map[string]struct {
		cr      *apikeyv1beta1.ApiKey
		mock    *MockBTCPayClient
		want    managed.ExternalObservation
		wantErr bool
	}{
		"NoIDYet": {
			cr:   &apikeyv1beta1.ApiKey{ObjectMeta: metav1.ObjectMeta{Name: "test-key"}},
			mock: &MockBTCPayClient{},
			want: managed.ExternalObservation{ResourceExists: false},
		},
		"NotFound": {
			cr: &apikeyv1beta1.ApiKey{
				ObjectMeta: metav1.ObjectMeta{Name: "test-key"},
				Status: apikeyv1beta1.ApiKeyStatus{
					AtProvider: apikeyv1beta1.ApiKeyObservation{ID: keyID},
				},
			},
			mock: &MockBTCPayClient{
				GetApiKeyFunc: func(ctx context.Context, id string) (*clients.ApiKey, error) {
					return nil, errors.New("API request failed with status 404")
				},
			},
			want: managed.ExternalObservation{ResourceExists: false},
		},
		"FoundUpToDate": {
			cr: &apikeyv1beta1.ApiKey{
				ObjectMeta: metav1.ObjectMeta{Name: "test-key", UID: types.UID("uid")},
				Spec: apikeyv1beta1.ApiKeySpec{
					ForProvider: apikeyv1beta1.ApiKeyParameters{
						Label:       "ops",
						Permissions: []string{"btcpay.store.canviewinvoices"},
					},
				},
				Status: apikeyv1beta1.ApiKeyStatus{
					AtProvider: apikeyv1beta1.ApiKeyObservation{ID: keyID},
				},
			},
			mock: &MockBTCPayClient{
				GetApiKeyFunc: func(ctx context.Context, id string) (*clients.ApiKey, error) {
					if id != keyID {
						t.Errorf("expected id %s, got %s", keyID, id)
					}
					return &clients.ApiKey{
						ID:          keyID,
						Label:       "ops",
						Permissions: []string{"btcpay.store.canviewinvoices"},
					}, nil
				},
			},
			want: managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: true},
		},
		"FoundNeedsUpdate": {
			cr: &apikeyv1beta1.ApiKey{
				ObjectMeta: metav1.ObjectMeta{Name: "test-key"},
				Spec: apikeyv1beta1.ApiKeySpec{
					ForProvider: apikeyv1beta1.ApiKeyParameters{
						Label:       "new-label",
						Permissions: []string{"btcpay.store.canviewinvoices"},
					},
				},
				Status: apikeyv1beta1.ApiKeyStatus{
					AtProvider: apikeyv1beta1.ApiKeyObservation{ID: keyID},
				},
			},
			mock: &MockBTCPayClient{
				GetApiKeyFunc: func(ctx context.Context, id string) (*clients.ApiKey, error) {
					return &clients.ApiKey{
						ID:          keyID,
						Label:       "old-label",
						Permissions: []string{"btcpay.store.canviewinvoices"},
					}, nil
				},
			},
			want: managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: false},
		},
		"GetError": {
			cr: &apikeyv1beta1.ApiKey{
				ObjectMeta: metav1.ObjectMeta{Name: "test-key"},
				Status: apikeyv1beta1.ApiKeyStatus{
					AtProvider: apikeyv1beta1.ApiKeyObservation{ID: keyID},
				},
			},
			mock: &MockBTCPayClient{
				GetApiKeyFunc: func(ctx context.Context, id string) (*clients.ApiKey, error) {
					return nil, errors.New("API request failed with status 500")
				},
			},
			wantErr: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ext := &external{client: tc.mock}
			got, err := ext.Observe(ctx, tc.cr)
			if tc.wantErr && err == nil {
				t.Fatal("expected error but got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.ResourceExists != tc.want.ResourceExists {
				t.Errorf("ResourceExists: got %v, want %v", got.ResourceExists, tc.want.ResourceExists)
			}
			if got.ResourceUpToDate != tc.want.ResourceUpToDate {
				t.Errorf("ResourceUpToDate: got %v, want %v", got.ResourceUpToDate, tc.want.ResourceUpToDate)
			}
		})
	}
}

func TestCreateDoesNotPersistSecretInStatus(t *testing.T) {
	ctx := context.Background()
	secret := "btcpay_secret_value"
	cr := &apikeyv1beta1.ApiKey{
		ObjectMeta: metav1.ObjectMeta{Name: "test-key"},
		Spec: apikeyv1beta1.ApiKeySpec{
			ForProvider: apikeyv1beta1.ApiKeyParameters{
				Label:       "ops",
				Permissions: []string{"btcpay.store.canviewinvoices"},
			},
		},
	}
	ext := &external{client: &MockBTCPayClient{
		CreateApiKeyFunc: func(ctx context.Context, req clients.CreateApiKeyRequest) (*clients.ApiKey, error) {
			if req.Label != "ops" {
				t.Errorf("expected label ops, got %s", req.Label)
			}
			return &clients.ApiKey{
				ID:          "new-id",
				Label:       req.Label,
				Permissions: req.Permissions,
				ApiKey:      secret,
			}, nil
		},
	}}

	got, err := ext.Create(ctx, cr)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if cr.Status.AtProvider.ApiKey != "" {
		t.Errorf("API key leaked into status: %q", cr.Status.AtProvider.ApiKey)
	}
	if cr.Status.AtProvider.ID != "new-id" {
		t.Errorf("ID = %q, want new-id", cr.Status.AtProvider.ID)
	}
	if string(got.ConnectionDetails["apiKey"]) != secret {
		t.Errorf("connection secret apiKey = %q, want %q", got.ConnectionDetails["apiKey"], secret)
	}
}

func TestDelete(t *testing.T) {
	ctx := context.Background()

	t.Run("empty ID is a no-op", func(t *testing.T) {
		ext := &external{client: &MockBTCPayClient{
			DeleteApiKeyFunc: func(ctx context.Context, id string) error {
				t.Fatal("DeleteApiKey should not be called")
				return nil
			},
		}}
		if _, err := ext.Delete(ctx, &apikeyv1beta1.ApiKey{}); err != nil {
			t.Fatalf("Delete: %v", err)
		}
	})

	t.Run("not found is ignored", func(t *testing.T) {
		ext := &external{client: &MockBTCPayClient{
			DeleteApiKeyFunc: func(ctx context.Context, id string) error {
				return errors.New("API request failed with status 404")
			},
		}}
		cr := &apikeyv1beta1.ApiKey{
			Status: apikeyv1beta1.ApiKeyStatus{
				AtProvider: apikeyv1beta1.ApiKeyObservation{ID: "gone"},
			},
		}
		if _, err := ext.Delete(ctx, cr); err != nil {
			t.Fatalf("Delete: %v", err)
		}
	})
}

func TestDisconnect(t *testing.T) {
	ext := &external{client: &MockBTCPayClient{}}
	if err := ext.Disconnect(context.Background()); err != nil {
		t.Fatalf("Disconnect: %v", err)
	}
}
