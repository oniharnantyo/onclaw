package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// TestDevices_ListMapsRows proves the read shape (add-device-pairing tasks
// 3.1, spec settings "Devices pane"): every enrolled device lists with name,
// curve, and the enrollment date; a touched device's last-seen crosses as a
// time while a never-seen device's stays null — and no public key or other
// secret material appears anywhere in the serialized row.
func TestDevices_ListMapsRows(t *testing.T) {
	ctx := context.Background()
	st := fake.New()
	svc := NewDevicesService(st.Devices())

	first, err := st.Devices().RegisterDevice(ctx, "Work laptop", make([]byte, 32), "ed25519")
	require.NoError(t, err)
	second, err := st.Devices().RegisterDevice(ctx, "Phone", []byte{1, 2, 3}, "p256")
	require.NoError(t, err)

	seen := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, st.Devices().TouchDevice(ctx, second.ID, seen))

	devices, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, devices, 2)

	// Enrollment order: the first-registered device leads.
	laptop, phone := devices[0], devices[1]
	require.Equal(t, first.ID, laptop.ID)
	require.Equal(t, "Work laptop", laptop.Name)
	require.Equal(t, "ed25519", laptop.Curve)
	require.False(t, laptop.CreatedAt.IsZero())
	require.Nil(t, laptop.LastSeenAt, "never-seen device: last-seen is null")

	require.Equal(t, second.ID, phone.ID)
	require.Equal(t, "Phone", phone.Name)
	require.Equal(t, "p256", phone.Curve)
	require.NotNil(t, phone.LastSeenAt)
	require.True(t, phone.LastSeenAt.Equal(seen))

	// The secret-free shape: the serialized rows never carry key material.
	raw, err := json.Marshal(devices)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "publicKey")
	require.NotContains(t, string(raw), "PublicKey")
	// The never-seen row serializes lastSeenAt as null, not "".
	require.Contains(t, string(raw), `"lastSeenAt":null`)
}

// TestDevices_ListEmpty proves an unpaired gateway lists empty (not nil).
func TestDevices_ListEmpty(t *testing.T) {
	svc := NewDevicesService(fake.New().Devices())

	devices, err := svc.List(context.Background())
	require.NoError(t, err)
	require.NotNil(t, devices)
	require.Empty(t, devices)
}

// TestDevices_RevokeRemovesDeviceAndSessions proves revoke delegates to the
// store's cascade: the device row and its sessions die together while the
// other device and its sessions are untouched (spec settings "Devices pane":
// revoking removes the device and terminates its sessions without affecting
// other devices).
func TestDevices_RevokeRemovesDeviceAndSessions(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	st := fake.New()
	svc := NewDevicesService(st.Devices())

	doomed, err := st.Devices().RegisterDevice(ctx, "Lost phone", make([]byte, 32), "ed25519")
	require.NoError(t, err)
	kept, err := st.Devices().RegisterDevice(ctx, "Desktop", []byte{9, 9}, "ed25519")
	require.NoError(t, err)

	doomedToken, _, err := st.Devices().MintSession(ctx, doomed.ID, now, time.Hour)
	require.NoError(t, err)
	keptToken, _, err := st.Devices().MintSession(ctx, kept.ID, now, time.Hour)
	require.NoError(t, err)

	require.NoError(t, svc.Revoke(ctx, doomed.ID))

	devices, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.Equal(t, kept.ID, devices[0].ID)

	// The revoked device's session died with it; the kept one still resolves.
	_, live, err := st.Devices().SessionDevice(ctx, doomedToken, now)
	require.NoError(t, err)
	require.False(t, live)
	_, live, err = st.Devices().SessionDevice(ctx, keptToken, now)
	require.NoError(t, err)
	require.True(t, live)
}

// TestDevices_RevokeUnknownDevice proves error propagation: an absent device
// reads as store.ErrNotFound and the remaining listing is untouched.
func TestDevices_RevokeUnknownDevice(t *testing.T) {
	ctx := context.Background()
	st := fake.New()
	svc := NewDevicesService(st.Devices())

	_, err := st.Devices().RegisterDevice(ctx, "Desktop", make([]byte, 32), "ed25519")
	require.NoError(t, err)

	err = svc.Revoke(ctx, 999)
	require.Error(t, err)
	require.True(t, errors.Is(err, store.ErrNotFound))

	devices, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, devices, 1)
}
