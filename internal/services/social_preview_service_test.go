package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/models"
)

func socialPreviewSeller(guid string) *models.User {
	return &models.User{
		ID:           7,
		FullName:     "Sergio Pérez",
		Role:         models.RoleSeller,
		Status:       models.StatusActive,
		ReferralGUID: &guid,
	}
}

func TestResolveSellerForPreviewRecordsNoVisit(t *testing.T) {
	guid := "seller-guid"
	visits := &fakeReferralRepo{}
	service := NewReferralService(visits, newFakeSellerRepo(socialPreviewSeller(guid)), &config.Config{})

	seller, err := service.ResolveSellerForPreview(context.Background(), guid)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if seller == nil || seller.FullName != "Sergio Pérez" {
		t.Fatalf("seller = %+v", seller)
	}
	if len(visits.visits) != 0 {
		t.Fatalf("visits recorded = %d, want 0", len(visits.visits))
	}
}

func TestResolveSellerForPreviewUnknownGUID(t *testing.T) {
	service := NewReferralService(&fakeReferralRepo{}, newFakeSellerRepo(), &config.Config{})

	if _, err := service.ResolveSellerForPreview(context.Background(), "missing"); !errors.Is(err, ErrReferralNotFound) {
		t.Fatalf("err = %v, want ErrReferralNotFound", err)
	}
	if _, err := service.ResolveSellerForPreview(context.Background(), "  "); !errors.Is(err, ErrReferralNotFound) {
		t.Fatalf("err = %v, want ErrReferralNotFound", err)
	}
}

func newSocialPreviewService(repo *fakeBrandingRepo, sellers *fakeSellerRepo) *SocialPreviewService {
	branding := NewBrandingService(repo, newFakeBrandingStorage(), nil)
	referral := NewReferralService(&fakeReferralRepo{}, sellers, &config.Config{})
	return NewSocialPreviewService(branding, referral, &config.Config{})
}

func TestSocialPreviewCardUsesBranding(t *testing.T) {
	logo := "/uploads/branding/2026/01/acme.webp"
	repo := &fakeBrandingRepo{row: &models.Branding{ID: 1, AppName: "Famahn", LogoPath: &logo}}
	service := newSocialPreviewService(repo, newFakeSellerRepo())

	card := service.Card(context.Background(), SocialPreviewInput{BaseURL: "https://api.example.com"})

	if card.Title != "Famahn" {
		t.Fatalf("title = %q", card.Title)
	}
	if card.ImageURL != "https://api.example.com/uploads/branding/2026/01/acme.webp" {
		t.Fatalf("image = %q", card.ImageURL)
	}
	if card.Description != socialPreviewDescriptionUI {
		t.Fatalf("description = %q", card.Description)
	}
	if card.TargetURL != "https://fintera.securexapp.com/" {
		t.Fatalf("target = %q", card.TargetURL)
	}
}

func TestSocialPreviewCardDefaultAppName(t *testing.T) {
	service := newSocialPreviewService(&fakeBrandingRepo{}, newFakeSellerRepo())

	card := service.Card(context.Background(), SocialPreviewInput{})
	if card.Title != models.DefaultAppName {
		t.Fatalf("title = %q, want %q", card.Title, models.DefaultAppName)
	}
	if card.ImageURL != "" {
		t.Fatalf("image = %q, want empty without a configured logo", card.ImageURL)
	}
}

func TestSocialPreviewCardPortalVariant(t *testing.T) {
	service := newSocialPreviewService(&fakeBrandingRepo{}, newFakeSellerRepo())

	card := service.Card(context.Background(), SocialPreviewInput{App: "portal", Path: "/proyectos"})
	if card.Description != socialPreviewDescriptionPortal {
		t.Fatalf("description = %q", card.Description)
	}
	if card.TargetURL != "https://portal.fintera.app/proyectos" {
		t.Fatalf("target = %q", card.TargetURL)
	}

	unknown := service.Card(context.Background(), SocialPreviewInput{App: "nonsense"})
	if unknown.Description != socialPreviewDescriptionUI {
		t.Fatalf("unknown app fallback description = %q", unknown.Description)
	}
}

func TestSocialPreviewCardPersonalizesWithSeller(t *testing.T) {
	guid := "seller-guid"
	repo := &fakeBrandingRepo{row: &models.Branding{ID: 1, AppName: "Famahn"}}
	visits := &fakeReferralRepo{}
	branding := NewBrandingService(repo, newFakeBrandingStorage(), nil)
	referral := NewReferralService(visits, newFakeSellerRepo(socialPreviewSeller(guid)), &config.Config{})
	service := NewSocialPreviewService(branding, referral, &config.Config{})

	card := service.Card(context.Background(), SocialPreviewInput{App: "portal", ReferralGUID: guid})
	if card.Title != "Soy Sergio Pérez, tu asesor de Famahn" {
		t.Fatalf("title = %q", card.Title)
	}
	if len(visits.visits) != 0 {
		t.Fatalf("visits recorded = %d, want 0", len(visits.visits))
	}
}

func TestSocialPreviewCardInvalidReferralFallsBack(t *testing.T) {
	service := newSocialPreviewService(&fakeBrandingRepo{}, newFakeSellerRepo())

	card := service.Card(context.Background(), SocialPreviewInput{ReferralGUID: "missing"})
	if card.Title != models.DefaultAppName {
		t.Fatalf("title = %q, want the generic card", card.Title)
	}
}

func TestSocialPreviewPathSanitization(t *testing.T) {
	cases := map[string]string{
		"":                   "/",
		"/contracts/42":      "/contracts/42",
		"contracts/42":       "/contracts/42",
		"/r/guid?utm=x#frag": "/r/guid",
	}
	for input, want := range cases {
		if got := socialPreviewPath(input); got != want {
			t.Fatalf("socialPreviewPath(%q) = %q, want %q", input, got, want)
		}
	}
	long := socialPreviewPath("/" + strings.Repeat("a", 600))
	if len(long) != 500 || !strings.HasPrefix(long, "/") {
		t.Fatalf("long path = %d chars, want the 500-char cap", len(long))
	}
}

func TestAbsolutizeURL(t *testing.T) {
	cases := []struct {
		url, base, want string
	}{
		{"", "https://api.example.com", ""},
		{"/uploads/a.webp", "https://api.example.com", "https://api.example.com/uploads/a.webp"},
		{"uploads/a.webp", "https://api.example.com/", "https://api.example.com/uploads/a.webp"},
		{"https://cdn.example.com/a.webp", "https://api.example.com", "https://cdn.example.com/a.webp"},
		{"/uploads/a.webp", "", ""},
	}
	for _, tc := range cases {
		if got := absolutizeURL(tc.url, tc.base); got != tc.want {
			t.Fatalf("absolutizeURL(%q, %q) = %q, want %q", tc.url, tc.base, got, tc.want)
		}
	}
}
