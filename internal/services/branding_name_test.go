package services

import (
	"context"
	"errors"
	"testing"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

type stubPDFBrandingRepo struct {
	branding *models.Branding
	err      error
}

func (r stubPDFBrandingRepo) Get(context.Context) (*models.Branding, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.branding, nil
}

func TestAppNameFromBranding(t *testing.T) {
	tests := []struct {
		name string
		repo BrandingProvider
		want string
	}{
		{
			name: "configured name is trimmed",
			repo: stubPDFBrandingRepo{branding: &models.Branding{AppName: "  Grupo Alpha  "}},
			want: "Grupo Alpha",
		},
		{
			name: "nil repo falls back",
			repo: nil,
			want: models.DefaultAppName,
		},
		{
			name: "missing row falls back",
			repo: stubPDFBrandingRepo{err: gorm.ErrRecordNotFound},
			want: models.DefaultAppName,
		},
		{
			name: "read error falls back",
			repo: stubPDFBrandingRepo{err: errors.New("db down")},
			want: models.DefaultAppName,
		},
		{
			name: "whitespace name falls back",
			repo: stubPDFBrandingRepo{branding: &models.Branding{AppName: "   "}},
			want: models.DefaultAppName,
		},
		{
			name: "nil branding falls back",
			repo: stubPDFBrandingRepo{},
			want: models.DefaultAppName,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, appNameFromBranding(context.Background(), test.repo))
		})
	}
}

func TestPdfBrandName(t *testing.T) {
	assert.Equal(t, models.DefaultAppName, pdfBrandName(""))
	assert.Equal(t, models.DefaultAppName, pdfBrandName("   "))
	assert.Equal(t, "Grupo Alpha", pdfBrandName("  Grupo Alpha  "))
	assert.Equal(t, "Grupo Alpha", pdfBrandName("Grupo Alpha"))
}
