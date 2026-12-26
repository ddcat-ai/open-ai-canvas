package main

import "testing"

func TestRequireExplicitLocationCoversBothRepairCommands(t *testing.T) {
	for _, command := range []string{"repair-asset-bytes", "repair-canvas-resources"} {
		t.Run(command, func(t *testing.T) {
			t.Setenv("CANVAS_BACKEND_DATA_DIR", "")
			t.Setenv("DATABASE_URL", "")
			if err := requireExplicitLocation(command); err == nil {
				t.Fatal("repair command without an explicit data location must be rejected")
			}
			t.Setenv("CANVAS_BACKEND_DATA_DIR", "/tmp/explicit-data")
			if err := requireExplicitLocation(command); err != nil {
				t.Fatalf("explicit data directory rejected: %v", err)
			}
			t.Setenv("CANVAS_BACKEND_DATA_DIR", "")
			t.Setenv("DATABASE_URL", "postgres://user:pass@example.invalid/db")
			if err := requireExplicitLocation(command); err != nil {
				t.Fatalf("explicit database URL rejected: %v", err)
			}
		})
	}
	t.Setenv("CANVAS_BACKEND_DATA_DIR", "")
	t.Setenv("DATABASE_URL", "")
	if err := requireExplicitLocation("up"); err != nil {
		t.Fatalf("non-repair command must not require an explicit data location: %v", err)
	}
}
