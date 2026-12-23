// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vm

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

type fakeVersionController struct {
	ServiceLifecycleController
	version string
	err     error
}

func (f fakeVersionController) ObserveServices(context.Context, ServiceLifecycleOptions) (ServiceLifecycleStatus, error) {
	return ServiceLifecycleStatus{Version: f.version}, f.err
}

func TestManagerCreateRecordsTheRunningServicesVersion(t *testing.T) {
	observeErr := errors.New("observe failed")
	installErr := errors.New("install failed")

	tests := []struct {
		name         string
		requested    string
		installed    string
		active       bool
		observeErr   error
		installErr   error
		wantInstalls int
		wantVersion  string
		wantErr      error
	}{
		{name: "older tag replaces base version", requested: "0.0.1", installed: "0.0.2", wantInstalls: 1, wantVersion: "0.0.1"},
		{name: "newer tag replaces base version", requested: "0.0.3", installed: "0.0.2", wantInstalls: 1, wantVersion: "0.0.3"},
		{name: "matching tag reuses", requested: "0.0.2", installed: "0.0.2", wantVersion: "0.0.2"},
		{name: "matching tag with v prefix reuses", requested: "v0.0.2", installed: "0.0.2", wantVersion: "0.0.2"},
		{name: "no tag reuses and records installed", installed: "0.0.2", wantVersion: "0.0.2"},
		{name: "latest reuses and records installed", requested: "latest", installed: "0.0.2", wantVersion: "0.0.2"},
		{name: "running services are also compared", requested: "0.0.1", installed: "0.0.2", active: true, wantInstalls: 1, wantVersion: "0.0.1"},
		{name: "unknown installed version installs the tag", requested: "0.0.1", wantInstalls: 1, wantVersion: "0.0.1"},
		{name: "version lookup failure saves nothing", requested: "0.0.1", observeErr: observeErr, wantErr: observeErr},
		{name: "install failure saves nothing", requested: "0.0.1", installed: "0.0.2", installErr: installErr, wantInstalls: 1, wantErr: installErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewFileStore(filepath.Join(t.TempDir(), "vms.yaml"))
			mp := &fakeMultipass{state: MultipassStateStopped, info: MultipassInfo{IPv4: "192.168.64.22"}}
			manager := &Manager{
				Store:             store,
				Multipass:         mp,
				Validator:         &fakeValidator{},
				Now:               time.Now,
				IDGenerator:       func() string { return "vm-clone" },
				PasswordGenerator: func() string { return "secret123!" },
				VNCPassword:       "noca-vnc",
			}
			_, packages, installer, status := configureCreateServiceDeployment(t, manager, "linux-arm64")
			status.active = tt.active
			packages.ref.Version = tt.wantVersion
			if tt.installErr != nil {
				packages.ref.Version = tt.requested
			}
			installer.err = tt.installErr
			manager.ServiceController = fakeVersionController{version: tt.installed, err: tt.observeErr}

			record, err := manager.Create(context.Background(), CreateOptions{NOCAServicesVersion: tt.requested})

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Create() error = %v, want %v", err, tt.wantErr)
			}
			if installer.calls != tt.wantInstalls {
				t.Fatalf("installs = %d, want %d", installer.calls, tt.wantInstalls)
			}
			for _, name := range mp.startNames {
				if name == defaultMultipassBaseName {
					t.Fatal("base VM was started; it must stay untouched")
				}
			}
			saved, listErr := store.List()
			if listErr != nil {
				t.Fatalf("List() error = %v", listErr)
			}
			if tt.wantErr != nil {
				if len(saved) != 0 {
					t.Fatalf("saved records = %#v, want none", saved)
				}
				return
			}
			if record.NOCAServicesVersion != tt.wantVersion {
				t.Fatalf("recorded version = %q, want %q", record.NOCAServicesVersion, tt.wantVersion)
			}
			if len(saved) != 1 || saved[0].NOCAServicesVersion != tt.wantVersion {
				t.Fatalf("saved records = %#v, want version %q", saved, tt.wantVersion)
			}
		})
	}
}
