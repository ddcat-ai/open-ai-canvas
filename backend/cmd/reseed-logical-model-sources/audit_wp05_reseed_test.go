package main

import (
	"testing"

	"yingce/backend/internal/migrationguard"
)

func TestReseedDecodeLegacyModelIDsRejectsInvalidJSON(t *testing.T) {
	if _, err := migrationguard.DecodeLegacyModelIDs(`["broken"`); err == nil {
		t.Fatal("invalid legacy model IDs JSON must return an error")
	}
	if ids, err := migrationguard.DecodeLegacyModelIDs("  "); err != nil || len(ids) != 0 {
		t.Fatalf("blank raw value: ids=%v err=%v", ids, err)
	}
	if ids, err := migrationguard.DecodeLegacyModelIDs(`["legacy-a"]`); err != nil || len(ids) != 1 || ids[0] != "legacy-a" {
		t.Fatalf("valid raw value: ids=%v err=%v", ids, err)
	}
}
