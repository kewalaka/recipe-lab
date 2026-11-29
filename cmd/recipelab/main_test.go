package main

import "testing"

func TestInitMediaStoreRequiresAzureInProd(t *testing.T) {
	if _, err := initMediaStore("prod", "", "images", "", t.TempDir()); err == nil {
		t.Fatal("expected error when APP_ENV=prod and AZURE_STORAGE_ACCOUNT is empty")
	}

	st, err := initMediaStore("dev", "", "images", "", t.TempDir())
	if err != nil {
		t.Fatalf("expected local store in dev, got error: %v", err)
	}
	if st == nil {
		t.Fatal("expected non-nil local media store")
	}
}
