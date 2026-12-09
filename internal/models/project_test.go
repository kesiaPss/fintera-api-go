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

func TestProjectResponseExposesTheDirectMarkup(t *testing.T) {
	project := Project{ID: 1, DirectFinancingMarkupPercent: 12}
	if got := project.ToResponse().DirectFinancingMarkupPercent; got != 12 {
		t.Errorf("admin markup = %v, want 12", got)
	}

	legacy := Project{ID: 2}
	if got := legacy.ToResponse().DirectFinancingMarkupPercent; got != 0 {
		t.Errorf("legacy admin markup = %v, want 0", got)
	}
}

func TestProjectMarkupDefaultsToZero(t *testing.T) {
	parsed, err := schema.Parse(&Project{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse project schema: %v", err)
	}

	field := parsed.LookUpField("direct_financing_markup_percent")
	if field == nil {
		t.Fatal("direct_financing_markup_percent field not found in project schema")
	}
	if !field.HasDefaultValue {
		t.Fatalf("expected direct_financing_markup_percent to define a default value")
	}

	transient := parsed.LookUpField("direct_financing_markup_provided")
	if transient != nil {
		t.Fatal("the transient provided flag must not be persisted")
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
