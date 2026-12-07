package models

import (
	"sync"
	"testing"

	"gorm.io/gorm/schema"
)

func TestProjectBeforeCreateAssignsGUID(t *testing.T) {
	project := &Project{}

	if err := project.BeforeCreate(nil); err != nil {
		t.Fatalf("BeforeCreate: %v", err)
	}
	if project.GUID == "" {
		t.Fatal("expected BeforeCreate to assign a GUID")
	}
}

func TestProjectBeforeCreatePreservesGUID(t *testing.T) {
	project := &Project{GUID: "existing-guid"}

	if err := project.BeforeCreate(nil); err != nil {
		t.Fatalf("BeforeCreate: %v", err)
	}
	if project.GUID != "existing-guid" {
		t.Fatalf("GUID = %q, want existing-guid", project.GUID)
	}
}

func TestProjectIsPublishedDefaultsToDraft(t *testing.T) {
	parsed, err := schema.Parse(&Project{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse project schema: %v", err)
	}

	field := parsed.LookUpField("is_published")
	if field == nil {
		t.Fatal("is_published field not found in project schema")
	}
	if !field.HasDefaultValue {
		t.Fatal("expected is_published to define a default value")
	}
	if field.DefaultValueInterface != false {
		t.Fatalf("is_published default = %v, want false", field.DefaultValueInterface)
	}
}
