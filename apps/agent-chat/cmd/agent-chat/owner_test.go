package main

import (
	"path/filepath"
	"testing"
)

func TestOwnerKeyPersistsPerDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "company.db")
	key, err := ownerToken(path)
	if err != nil || len(key) != 68 {
		t.Fatal("invalid generated key")
	}
	same, err := ownerToken(path)
	if err != nil || same != key {
		t.Fatal("owner key changed after restart")
	}
	other, err := ownerToken(path + "-second")
	if err != nil || other == key {
		t.Fatal("unexpected shared key")
	}
}
