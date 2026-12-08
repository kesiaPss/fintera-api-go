package models

import "testing"

func TestUserCollaboratorHelpers(t *testing.T) {
	collaborator := &User{Role: RoleCollaborator}
	if !collaborator.IsCollaborator() {
		t.Fatal("collaborator role must be recognized")
	}
	if collaborator.IsAdmin() {
		t.Fatal("collaborator is not an administrator")
	}
	if !collaborator.IsAdminOrCollaborator() {
		t.Fatal("collaborator must pass the staff helper")
	}

	admin := &User{Role: RoleAdmin}
	if !admin.IsAdminOrCollaborator() {
		t.Fatal("admin must pass the staff helper")
	}

	seller := &User{Role: RoleSeller}
	if seller.IsAdminOrCollaborator() || seller.IsCollaborator() {
		t.Fatal("seller is not staff for the admin/collaborator guard")
	}
}

func TestIsValidRole(t *testing.T) {
	for _, role := range []string{RoleAdmin, RoleCollaborator, RoleSeller, RoleUser} {
		if !IsValidRole(role) {
			t.Fatalf("%q must be a valid role", role)
		}
	}
	for _, role := range []string{"", "wizard", "Admin", "COLLABORATOR"} {
		if IsValidRole(role) {
			t.Fatalf("%q must not be a valid role", role)
		}
	}
}

func TestCollaboratorDoesNotGetSellerDefaults(t *testing.T) {
	collaborator := &User{Role: RoleCollaborator}
	if err := collaborator.BeforeCreate(nil); err != nil {
		t.Fatalf("BeforeCreate: %v", err)
	}
	if collaborator.Score != 0 || collaborator.ScoreLevel != "" {
		t.Fatalf("collaborator must not receive seller defaults: score=%d level=%q",
			collaborator.Score, collaborator.ScoreLevel)
	}

	seller := &User{Role: RoleSeller}
	if err := seller.BeforeCreate(nil); err != nil {
		t.Fatalf("BeforeCreate: %v", err)
	}
	if seller.Score != 100 || seller.ScoreLevel != ScoreLevelHigh {
		t.Fatalf("seller defaults changed: score=%d level=%q", seller.Score, seller.ScoreLevel)
	}
}
