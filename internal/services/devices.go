package services

import (
	"context"
	"fmt"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
)

// DeviceView is one enrolled device's read shape, as bound to the settings
// UI (add-device-pairing tasks 3.1, spec settings "Devices pane"): the
// display name, the key curve, the enrollment date, and last-seen only. The
// public key — and every code/session material, none of which this service
// ever reads — is deliberately absent: the pane renders no secret material.
type DeviceView struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Curve is the device key's curve: "ed25519" or "p256".
	Curve string `json:"curve"`
	// CreatedAt is the enrollment date.
	CreatedAt time.Time `json:"createdAt"`
	// LastSeenAt is the newest authenticated activity; nil when the device
	// has never authenticated (the store's zero time — the pane renders
	// "never").
	LastSeenAt *time.Time `json:"lastSeenAt"`
}

// DevicesService is the bound service for the settings UI's Devices pane
// (add-device-pairing tasks 3.1, spec settings "Devices pane"): the enrolled
// devices' secret-free listing and the revoke action. Revocation deletes the
// device row and its session rows together (the store's cascade), so the
// revoked device's sessions terminate immediately while other devices are
// untouched.
type DevicesService struct {
	devices store.DeviceStore
}

// NewDevicesService returns the devices service over the device store.
func NewDevicesService(devices store.DeviceStore) *DevicesService {
	return &DevicesService{devices: devices}
}

// List returns every enrolled device as its secret-free view, in the store's
// enrollment order. The result is empty (not nil) when no device is
// enrolled.
func (s *DevicesService) List(ctx context.Context) ([]DeviceView, error) {
	devices, err := s.devices.Devices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	out := make([]DeviceView, 0, len(devices))
	for _, dev := range devices {
		out = append(out, newDeviceView(dev))
	}
	return out, nil
}

// Revoke deletes one device; its sessions die with it through the store's
// cascade. store.ErrNotFound when the device is absent.
func (s *DevicesService) Revoke(ctx context.Context, deviceID int64) error {
	if err := s.devices.RevokeDevice(ctx, deviceID); err != nil {
		return fmt.Errorf("revoke device %d: %w", deviceID, err)
	}
	return nil
}

// newDeviceView projects a stored device onto the read shape. The public key
// is consumed here and never crosses the boundary.
func newDeviceView(dev store.Device) DeviceView {
	view := DeviceView{
		ID:        dev.ID,
		Name:      dev.Name,
		Curve:     dev.Curve,
		CreatedAt: dev.CreatedAt,
	}
	if !dev.LastSeenAt.IsZero() {
		seen := dev.LastSeenAt
		view.LastSeenAt = &seen
	}
	return view
}
