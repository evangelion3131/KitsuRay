package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileTransactionRollbackRestoresOriginal(t *testing.T) {
	root := t.TempDir()
	stage := t.TempDir()
	target := filepath.Join(root, "helper")
	if err := os.WriteFile(target, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "helper"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	transaction, err := beginFileTransaction(root, stage, []string{"helper"})
	if err != nil {
		t.Fatal(err)
	}
	if err := transaction.Rollback(); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != "old" {
		t.Fatalf("rolled-back content = %q, err = %v", content, err)
	}
}

func TestFileTransactionCommitReplacesFile(t *testing.T) {
	root := t.TempDir()
	stage := t.TempDir()
	target := filepath.Join(root, "helper")
	if err := os.WriteFile(target, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "helper"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	transaction, err := beginFileTransaction(root, stage, []string{"helper"})
	if err != nil {
		t.Fatal(err)
	}
	if err := transaction.Commit(); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != "new" {
		t.Fatalf("committed content = %q, err = %v", content, err)
	}
}

func TestFileTransactionRollbackRestoresDeletedFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "obsolete.js")
	if err := os.WriteFile(target, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	transaction, err := beginFileTransactionWithDeletes(root, t.TempDir(), nil, []string{"obsolete.js"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("deleted file remains before rollback: %v", err)
	}
	if err := transaction.Rollback(); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != "old" {
		t.Fatalf("restored file = %q, err = %v", content, err)
	}
}

func TestDirectoryWritable(t *testing.T) {
	if err := directoryWritable(t.TempDir()); err != nil {
		t.Fatalf("writable directory rejected: %v", err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if err := directoryWritable(missing); err == nil {
		t.Fatal("missing directory accepted")
	}
}

func TestValidateRelativePath(t *testing.T) {
	for _, name := range []string{"../outside", "/absolute", `..\outside`, "folder/../../outside"} {
		if err := validateRelativePath(name); err == nil {
			t.Errorf("unsafe path %q accepted", name)
		}
	}
}
