package main

import (
	"bytes"
	"os"
	"testing"
)

func TestComputedFields(t *testing.T) {
	got, err := os.ReadFile("../computed_equal.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, generate()) {
		t.Fatal("style fields changed, run go generate ./internal/css/style")
	}
}
