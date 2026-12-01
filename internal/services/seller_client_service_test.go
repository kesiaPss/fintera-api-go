package services

import (
	"context"
	"testing"
	"time"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
)

// fakePortfolioUserRepo implements only what the portfolio queries touch.
type fakePortfolioUserRepo struct {
	repository.UserRepository
	seller    *models.User
	target    *models.User
	clients   []models.User
	owned     []models.User
	movedTo   uint
	movedIDs  []uint
	allCounts map[uint]int64
}

func (f *fakePortfolioUserRepo) FindByID(_ context.Context, id uint) (*models.User, error) {
	if f.seller != nil && f.seller.ID == id {
		return f.seller, nil
	}
	if f.target != nil && f.target.ID == id {
		return f.target, nil
	}
	return nil, repositoryNotFound()
}

func (f *fakePortfolioUserRepo) FindByIDs(_ context.Context, ids []uint) ([]models.User, error) {
	var out []models.User
	for _, id := range ids {
		if f.target != nil && f.target.ID == id {
			out = append(out, *f.target)
		}
	}
	return out, nil
}

func (f *fakePortfolioUserRepo) ListClientsByCreator(_ context.Context, _ uint, _ string, _, _ int) ([]models.User, int64, error) {
	return f.clients, int64(len(f.clients)), nil
}

func (f *fakePortfolioUserRepo) FindClientsOwnedBy(_ context.Context, _ uint, clientIDs []uint) ([]models.User, error) {
	wanted := make(map[uint]struct{}, len(clientIDs))
	for _, id := range clientIDs {
		wanted[id] = struct{}{}
	}
	var out []models.User
	for _, client := range f.owned {
		if _, ok := wanted[client.ID]; ok {
			out = append(out, client)
		}
	}
	return out, nil
}

func (f *fakePortfolioUserRepo) ReassignClients(_ context.Context, clientIDs []uint, _, toID uint) (int64, error) {
	f.movedIDs = append(f.movedIDs, clientIDs...)
	f.movedTo = toID
	return int64(len(clientIDs)), nil
}

func (f *fakePortfolioUserRepo) CountAllClientsByCreator(_ context.Context, _ []uint) (map[uint]int64, error) {
	return f.allCounts, nil
}

// fakePortfolioContractRepo returns the preset portfolio rows and overdue set.
type fakePortfolioContractRepo struct {
	repository.ContractRepository
	rows    []models.PortfolioContractRow
	overdue map[uint]bool
}

func (f *fakePortfolioContractRepo) PortfolioContractsByApplicants(context.Context, []uint) ([]models.PortfolioContractRow, error) {
	return f.rows, nil
}

func (f *fakePortfolioContractRepo) ClientIDsWithOverdueInstallments(context.Context, []uint) (map[uint]bool, error) {
	return f.overdue, nil
}

func portfolioUser(id uint, name string, creator uint) models.User {
	created := creator
	return models.User{
		ID:        id,
		FullName:  name,
		Email:     name + "@example.com",
		Role:      models.RoleUser,
		Status:    models.StatusActive,
		CreatedBy: &created,
		CreatedAt: time.Date(2026, 2, 10+int(id), 1, 0, 0, 0, time.UTC),
	}
}

func newPortfolioService(clients []models.User, rows []models.PortfolioContractRow, overdue map[uint]bool) (*UserService, *fakePortfolioUserRepo) {
	seller := &models.User{ID: 1, FullName: "Cristofer Hernandez", Role: models.RoleSeller, Status: models.StatusActive}
	userRepo := &fakePortfolioUserRepo{seller: seller, clients: clients}
	contractRepo := &fakePortfolioContractRepo{rows: rows, overdue: overdue}
	service := &UserService{repo: userRepo, contractRepo: contractRepo}
	return service, userRepo
}

func TestSellerClientsDerivesStatesAndSubtotal(t *testing.T) {
	created := uint(1)
	clients := []models.User{
		portfolioUser(10, "Milton", created), // two contracts → active
		portfolioUser(11, "Jose", created),   // contract with overdue → mora
		portfolioUser(12, "Karla", created),  // pending reservation → reserva
		portfolioUser(13, "Ana", created),    // nothing → prospecto
	}
	rows := []models.PortfolioContractRow{
		{ContractID: 16, ApplicantUserID: 10, LotName: "Lote 011", ProjectName: "Mar de Plata", Status: models.ContractStatusApproved, CreatedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)},
		{ContractID: 12, ApplicantUserID: 10, LotName: "Lote 012", ProjectName: "Mar de Plata", Status: models.ContractStatusSigned, CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{ContractID: 21, ApplicantUserID: 11, LotName: "Lote 018", ProjectName: "Jaguar", Status: models.ContractStatusApproved, CreatedAt: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)},
		{ContractID: 30, ApplicantUserID: 12, LotName: "Lote 007", ProjectName: "Costamar", Status: models.ContractStatusPending, CreatedAt: time.Date(2026, 1, 9, 0, 0, 0, 0, time.UTC)},
	}
	service, _ := newPortfolioService(clients, rows, map[uint]bool{11: true})

	result, err := service.SellerClients(context.Background(), 1, "", 1, 50)
	if err != nil {
		t.Fatal(err)
	}

	byID := make(map[uint]models.PortfolioClient, len(result.Clients))
	for _, client := range result.Clients {
		byID[client.ID] = client
	}
	if got := byID[10].State; got != models.ClientStateActive {
		t.Fatalf("Milton state = %q", got)
	}
	// Contracts keep the query order (oldest first) so the cell stacks #12 · #16
	// exactly as the row is read.
	if len(byID[10].Contracts) != 2 || byID[10].Contracts[0].ID != 16 {
		t.Fatalf("Milton contracts = %+v", byID[10].Contracts)
	}
	if byID[10].Contracts[0].LotName != "Lote 011" || byID[10].Contracts[0].ProjectName != "Mar de Plata" {
		t.Fatalf("Milton contract line = %+v", byID[10].Contracts[0])
	}
	if got := byID[11].State; got != models.ClientStateMora {
		t.Fatalf("Jose state = %q", got)
	}
	if got := byID[12].State; got != models.ClientStateReservation {
		t.Fatalf("Karla state = %q", got)
	}
	if byID[12].ReservedLot == nil || byID[12].ReservedLot.LotName != "Lote 007" {
		t.Fatalf("Karla reserved lot = %+v", byID[12].ReservedLot)
	}
	if len(byID[12].Contracts) != 0 {
		t.Fatalf("Karla must not list the reservation as a contract: %+v", byID[12].Contracts)
	}
	if got := byID[13].State; got != models.ClientStateProspect {
		t.Fatalf("Ana state = %q", got)
	}
	if byID[13].ReservedLot != nil {
		t.Fatalf("Ana reserved lot = %+v", byID[13].ReservedLot)
	}

	if result.Summary.Clients != 4 || result.Summary.Contracts != 3 ||
		result.Summary.InReservation != 1 || result.Summary.Prospects != 1 {
		t.Fatalf("summary = %+v", result.Summary)
	}
	if result.Total != 4 {
		t.Fatalf("total = %d", result.Total)
	}
}

func TestSellerClientsRejectsNonSellers(t *testing.T) {
	client := &models.User{ID: 9, Role: models.RoleUser}
	service := &UserService{repo: &fakePortfolioUserRepo{seller: client}}
	if _, err := service.SellerClients(context.Background(), 9, "", 1, 50); err == nil {
		t.Fatal("expected an error for a non-seller portfolio")
	}
}

func TestSellerClientsPaginatesAndSummarizesWholeBook(t *testing.T) {
	created := uint(1)
	clients := make([]models.User, 0, 3)
	for id := uint(10); id < 13; id++ {
		clients = append(clients, portfolioUser(id, "Cliente", created))
	}
	service, _ := newPortfolioService(clients, nil, nil)

	result, err := service.SellerClients(context.Background(), 1, "", 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Clients) != 1 || result.Clients[0].ID != 11 {
		t.Fatalf("page 2 = %+v", result.Clients)
	}
	// The subtotal counts the whole portfolio, not the current page.
	if result.Summary.Clients != 3 || result.Total != 3 {
		t.Fatalf("summary = %+v total = %d", result.Summary, result.Total)
	}
}

func TestReassignClientsMovesSelectedBook(t *testing.T) {
	origin := &models.User{ID: 1, FullName: "Cristofer", Role: models.RoleSeller, Status: models.StatusActive}
	target := &models.User{ID: 2, FullName: "Daniela", Role: models.RoleSeller, Status: models.StatusActive}
	selected := portfolioUser(10, "Milton", origin.ID)
	service := &UserService{
		repo: &fakePortfolioUserRepo{
			seller:    origin,
			target:    target,
			owned:     []models.User{selected},
			allCounts: map[uint]int64{1: 0},
		},
	}

	moved, remaining, err := service.ReassignClients(context.Background(), 1, 2, []uint{10}, 99, "cambio de zona")
	if err != nil {
		t.Fatal(err)
	}
	if moved != 1 || remaining != 0 {
		t.Fatalf("moved = %d remaining = %d", moved, remaining)
	}
	repo := service.repo.(*fakePortfolioUserRepo)
	if len(repo.movedIDs) != 1 || repo.movedIDs[0] != 10 || repo.movedTo != 2 {
		t.Fatalf("repo moves = %+v to %d", repo.movedIDs, repo.movedTo)
	}
}

func TestReassignClientsRejectsInactiveTarget(t *testing.T) {
	origin := &models.User{ID: 1, FullName: "Cristofer", Role: models.RoleSeller, Status: models.StatusActive}
	inactive := &models.User{ID: 2, FullName: "Daniela", Role: models.RoleSeller, Status: models.StatusInactive}
	service := &UserService{repo: &fakePortfolioUserRepo{seller: origin, target: inactive}}

	if _, _, err := service.ReassignClients(context.Background(), 1, 2, []uint{10}, 99, ""); err == nil {
		t.Fatal("expected rejection of an inactive target seller")
	}
}

func TestReassignClientsRejectsNonSellerTarget(t *testing.T) {
	origin := &models.User{ID: 1, FullName: "Cristofer", Role: models.RoleSeller, Status: models.StatusActive}
	admin := &models.User{ID: 2, FullName: "Admin", Role: models.RoleAdmin, Status: models.StatusActive}
	service := &UserService{repo: &fakePortfolioUserRepo{seller: origin, target: admin}}

	if _, _, err := service.ReassignClients(context.Background(), 1, 2, []uint{10}, 99, ""); err == nil {
		t.Fatal("expected rejection of a non-seller target")
	}
}

func TestReassignClientsSkipsAlreadyMovedClients(t *testing.T) {
	origin := &models.User{ID: 1, FullName: "Cristofer", Role: models.RoleSeller, Status: models.StatusActive}
	target := &models.User{ID: 2, FullName: "Daniela", Role: models.RoleSeller, Status: models.StatusActive}
	// The fake reports no owned client: the selection moved concurrently.
	service := &UserService{repo: &fakePortfolioUserRepo{seller: origin, target: target}}

	if _, _, err := service.ReassignClients(context.Background(), 1, 2, []uint{10}, 99, ""); err == nil {
		t.Fatal("expected rejection when no selected client is still owned")
	}
}

func TestReassignClientsRequiresTargetAndSelection(t *testing.T) {
	origin := &models.User{ID: 1, Role: models.RoleSeller, Status: models.StatusActive}
	service := &UserService{repo: &fakePortfolioUserRepo{seller: origin}}

	if _, _, err := service.ReassignClients(context.Background(), 1, 0, []uint{10}, 99, ""); err == nil {
		t.Fatal("expected rejection without a target seller")
	}
	if _, _, err := service.ReassignClients(context.Background(), 1, 1, []uint{10}, 99, ""); err == nil {
		t.Fatal("expected rejection when origin and target are the same seller")
	}
	if _, _, err := service.ReassignClients(context.Background(), 1, 2, nil, 99, ""); err == nil {
		t.Fatal("expected rejection without selected clients")
	}
}

// The unfiltered view is the all-sellers book: no seller lookup happens, and the
// per-row creator is what identifies each owner.
func TestSellerClientsWithoutSellerListsEveryBook(t *testing.T) {
	creatorA := uint(1)
	creatorB := uint(2)
	clients := []models.User{
		{ID: 10, FullName: "  Milton Perez  ", Role: models.RoleUser, CreatedBy: &creatorA},
		{ID: 11, FullName: "Ana Torres", Role: models.RoleUser, CreatedBy: &creatorB},
	}
	userRepo := &fakePortfolioUserRepo{
		clients: clients,
		target:  &models.User{ID: 2, FullName: "Daniela", Role: models.RoleSeller},
	}
	service := &UserService{repo: userRepo, contractRepo: &fakePortfolioContractRepo{}}

	result, err := service.SellerClients(context.Background(), 0, "", 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if result.SellerName != "" {
		t.Fatalf("unfiltered view must not name a seller, got %q", result.SellerName)
	}
	if len(result.Clients) != 2 {
		t.Fatalf("clients = %d", len(result.Clients))
	}
	// Names arrive trimmed so a stored trailing space cannot leak into the UI.
	if result.Clients[0].FullName != "Milton Perez" {
		t.Fatalf("client name = %q", result.Clients[0].FullName)
	}
	if result.Summary.Clients != 2 || result.Summary.Prospects != 2 {
		t.Fatalf("summary = %+v", result.Summary)
	}
}
