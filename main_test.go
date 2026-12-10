package main

import (
	"testing"

	"github.com/protocgen/proto2type/generator"
)

func TestPresetFlag(t *testing.T) {
	t.Run("zod-v4-strict", func(t *testing.T) {
		opts := &generator.Options{}
		f := presetFlag{opts: opts}
		if err := f.Set("zod-v4-strict"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := f.String(); got != "zod-v4-strict" {
			t.Errorf("String() = %q, want %q", got, "zod-v4-strict")
		}
		if opts.TSPreset != "zod-v4-strict" {
			t.Errorf("TSPreset = %q, want %q", opts.TSPreset, "zod-v4-strict")
		}
		if opts.TSZodVersion != "v4" {
			t.Errorf("TSZodVersion = %q, want %q", opts.TSZodVersion, "v4")
		}
		if !opts.TSStrict {
			t.Errorf("TSStrict = false, want true")
		}
		if !opts.TSExplicitTypes {
			t.Errorf("TSExplicitTypes = false, want true")
		}
		if opts.Validate != "true" {
			t.Errorf("Validate = %q, want %q", opts.Validate, "true")
		}
	})

	t.Run("zod-strict", func(t *testing.T) {
		opts := &generator.Options{}
		f := presetFlag{opts: opts}
		if err := f.Set("zod-strict"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := f.String(); got != "zod-strict" {
			t.Errorf("String() = %q, want %q", got, "zod-strict")
		}
		if opts.TSPreset != "zod-strict" {
			t.Errorf("TSPreset = %q, want %q", opts.TSPreset, "zod-strict")
		}
		if opts.TSZodVersion != "" {
			t.Errorf("TSZodVersion = %q, want empty", opts.TSZodVersion)
		}
		if !opts.TSStrict {
			t.Errorf("TSStrict = false, want true")
		}
		if !opts.TSExplicitTypes {
			t.Errorf("TSExplicitTypes = false, want true")
		}
		if opts.Validate != "true" {
			t.Errorf("Validate = %q, want %q", opts.Validate, "true")
		}
	})

	t.Run("types-only", func(t *testing.T) {
		opts := &generator.Options{}
		f := presetFlag{opts: opts}
		if err := f.Set("types-only"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := f.String(); got != "types-only" {
			t.Errorf("String() = %q, want %q", got, "types-only")
		}
		if opts.TSPreset != "types-only" {
			t.Errorf("TSPreset = %q, want %q", opts.TSPreset, "types-only")
		}
		if !opts.TSTypesOnly {
			t.Errorf("TSTypesOnly = false, want true")
		}
	})
}

func TestStringListFlag(t *testing.T) {
	opts := &generator.Options{}
	f := stringListFlag{dst: &opts.JSONSchemaExcludeTypes}
	if err := f.Set("azra.common.v1.AuditContext"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := f.Set("  azra.common.v1.DebugInfo "); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := f.Set(""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "azra.common.v1.AuditContext+azra.common.v1.DebugInfo"
	if got := f.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}
