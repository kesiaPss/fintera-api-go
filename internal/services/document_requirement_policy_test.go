package services

import (
	"context"
	"errors"
	"testing"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// The deployment settings, not the legacy flag, decide which documents a
// reservation needs once both frontends ship.

func TestCreateRejectsMissingDocumentsDrivenBySettings(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(true, false, false))

	fixture := newIdentityCreationFixtureWithOverride(t, false, false)
	fixture.contracts.On("Create", mock.Anything, mock.AnythingOfType("*models.Contract")).Return(nil)

	// Only the DNI is required here; the RTN is optional for this deployment.
	_, err := fixture.service.CreateWithIdentityDocuments(
		context.Background(), fixture.contract(), ContractAssignmentInput{},
		[]IdentityDocumentUpload{
			{Kind: models.IdentityDocumentKindRTN, Header: newUploadFile(t, "rtn.png", "image/png", tinyPNG(t))},
		}, nil,
	)
	require.Error(t, err)

	var required ErrIdentityDocumentsRequired
	require.True(t, errors.As(err, &required))
	assert.Equal(t, []string{models.IdentityDocumentKindDNI}, required.Missing)
	fixture.contracts.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestCreateAcceptsWhenTheOptionalDocumentsAreAbsent(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(false, false, false))

	fixture := newIdentityCreationFixtureWithOverride(t, false, false)
	fixture.contracts.On("Create", mock.Anything, mock.AnythingOfType("*models.Contract")).Return(nil)

	result, err := fixture.service.CreateWithIdentityDocuments(
		context.Background(), fixture.contract(), ContractAssignmentInput{}, nil, nil,
	)
	require.NoError(t, err)
	assert.Empty(t, result.Filled)
	fixture.contracts.AssertCalled(t, "Create", mock.Anything, mock.AnythingOfType("*models.Contract"))
}

func TestCreateRequiresTheIncomeProofOnlyWhenConfigured(t *testing.T) {
	withSchedulePolicy(t, documentPolicy(true, true, true))

	fixture := newIdentityCreationFixtureWithOverride(t, false, false)
	fixture.contracts.On("Create", mock.Anything, mock.AnythingOfType("*models.Contract")).Return(nil)

	uploads := []IdentityDocumentUpload{
		{Kind: models.IdentityDocumentKindDNI, Header: newUploadFile(t, "dni.png", "image/png", tinyPNG(t))},
		{Kind: models.IdentityDocumentKindRTN, Header: newUploadFile(t, "rtn.png", "image/png", tinyPNG(t))},
	}

	_, err := fixture.service.CreateWithIdentityDocuments(
		context.Background(), fixture.contract(), ContractAssignmentInput{}, uploads, nil,
	)
	require.Error(t, err)

	var required ErrIdentityDocumentsRequired
	require.True(t, errors.As(err, &required))
	assert.Equal(t, []string{DocumentRequirementIncome}, required.Missing)

	// With an attachment the requirement is satisfied and the contract is
	// created. The attachment path is a stored file, so the fixture hands over
	// a path the service can link.
	withSchedulePolicy(t, documentPolicy(true, true, false))
	result, err := fixture.service.CreateWithIdentityDocuments(
		context.Background(), fixture.contract(), ContractAssignmentInput{}, uploads, nil,
	)
	require.NoError(t, err)
	assert.Len(t, result.Filled, 2)
}
