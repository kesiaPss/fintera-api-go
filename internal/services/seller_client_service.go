package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/sjperalta/fintera-api/internal/models"
)

// Portfolio page defaults. A seller's book is small enough that the summary is
// computed over every matching client instead of a second aggregate query.
const (
	sellerClientsPerPage    = 50
	sellerClientsMaxPerPage = 200
)

// SellerClientsResult is one page of a seller's portfolio plus the subtotal the
// header renders.
type SellerClientsResult struct {
	Clients    []models.PortfolioClient
	Total      int64
	Summary    models.PortfolioSummary
	SellerName string
}

// SellerClients lists the clients a seller registered, with the contract lines,
// the reserved lot and the derived state the portfolio page shows. sellerID 0
// lists every seller's clients: each row still reports its creator, which is what
// identifies the owner in the unfiltered view.
func (s *UserService) SellerClients(ctx context.Context, sellerID uint, search string, page, perPage int) (*SellerClientsResult, error) {
	if page < 1 {
		page = 1
	}
	if perPage <= 0 {
		perPage = sellerClientsPerPage
	}
	if perPage > sellerClientsMaxPerPage {
		perPage = sellerClientsMaxPerPage
	}

	var sellerName string
	if sellerID > 0 {
		seller, err := s.repo.FindByID(ctx, sellerID)
		if err != nil {
			return nil, fmt.Errorf("vendedor no encontrado")
		}
		if !seller.IsSeller() {
			return nil, fmt.Errorf("el usuario no es vendedor")
		}
		sellerName = strings.TrimSpace(seller.FullName)
	}

	clients, total, err := s.repo.ListClientsByCreator(ctx, sellerID, search, 0, 0)
	if err != nil {
		return nil, err
	}

	ids := make([]uint, 0, len(clients))
	for i := range clients {
		ids = append(ids, clients[i].ID)
	}

	rows, err := s.contractRepo.PortfolioContractsByApplicants(ctx, ids)
	if err != nil {
		return nil, err
	}
	overdue, err := s.contractRepo.ClientIDsWithOverdueInstallments(ctx, ids)
	if err != nil {
		return nil, err
	}
	creators, err := s.creatorsOf(ctx, clients)
	if err != nil {
		return nil, err
	}

	byClient := make(map[uint][]models.PortfolioContractRow, len(ids))
	for _, row := range rows {
		byClient[row.ApplicantUserID] = append(byClient[row.ApplicantUserID], row)
	}

	summary := models.PortfolioSummary{Clients: int64(len(clients))}
	build := make([]models.PortfolioClient, 0, len(clients))
	for i := range clients {
		client := &clients[i]
		portfolio := byClient[client.ID]
		row := models.PortfolioClient{
			ID:         client.ID,
			FullName:   strings.TrimSpace(client.FullName),
			Email:      client.Email,
			Phone:      client.Phone,
			Identity:   client.Identity,
			Status:     client.Status,
			Historical: client.HistoricalClient,
			CreatedAt:  client.CreatedAt,
			CreatorID:  client.CreatedBy,
			Contracts:  []models.PortfolioContract{},
			State:      models.ClientStateProspect,
		}
		if creator, ok := creators[client.ID]; ok && creator != nil {
			row.CreatorName = strings.TrimSpace(creator.FullName)
			row.CreatorRole = creator.Role
		}

		var hasContract, hasReservation bool
		for _, contractRow := range portfolio {
			switch contractRow.Status {
			case models.ContractStatusPending, models.ContractStatusSubmitted:
				hasReservation = true
				if row.ReservedLot == nil {
					row.ReservedLot = &models.PortfolioReservedLot{
						ContractID:  contractRow.ContractID,
						LotName:     contractRow.LotName,
						ProjectName: contractRow.ProjectName,
					}
				}
			default:
				hasContract = true
				summary.Contracts++
				row.Contracts = append(row.Contracts, models.PortfolioContract{
					ID:          contractRow.ContractID,
					LotName:     contractRow.LotName,
					ProjectName: contractRow.ProjectName,
					Status:      contractRow.Status,
					CreatedAt:   contractRow.CreatedAt,
				})
			}
		}

		switch {
		case hasContract && overdue[client.ID]:
			row.State = models.ClientStateMora
		case hasContract:
			row.State = models.ClientStateActive
		case hasReservation:
			row.State = models.ClientStateReservation
			summary.InReservation++
		default:
			summary.Prospects++
		}
		build = append(build, row)
	}

	pageRows := pageSlice(build, page, perPage)
	return &SellerClientsResult{
		Clients:    pageRows,
		Total:      total,
		Summary:    summary,
		SellerName: sellerName,
	}, nil
}

// creatorsOf resolves the user that registered each client. Clients are usually
// created by the portfolio's seller, but an admin may have registered one, and
// the page keeps the real creator for auditing.
func (s *UserService) creatorsOf(ctx context.Context, clients []models.User) (map[uint]*models.User, error) {
	creatorIDs := make([]uint, 0, len(clients))
	seen := make(map[uint]struct{}, len(clients))
	for i := range clients {
		id := clients[i].CreatedBy
		if id == nil || *id == 0 {
			continue
		}
		if _, ok := seen[*id]; ok {
			continue
		}
		seen[*id] = struct{}{}
		creatorIDs = append(creatorIDs, *id)
	}
	if len(creatorIDs) == 0 {
		return nil, nil
	}
	users, err := s.repo.FindByIDs(ctx, creatorIDs)
	if err != nil {
		return nil, err
	}
	byID := make(map[uint]*models.User, len(users))
	for i := range users {
		byID[users[i].ID] = &users[i]
	}
	out := make(map[uint]*models.User, len(clients))
	for i := range clients {
		if clients[i].CreatedBy != nil {
			out[clients[i].ID] = byID[*clients[i].CreatedBy]
		}
	}
	return out, nil
}

// pageSlice returns the requested page of an already ordered slice.
func pageSlice(clients []models.PortfolioClient, page, perPage int) []models.PortfolioClient {
	start := (page - 1) * perPage
	if start >= len(clients) {
		return []models.PortfolioClient{}
	}
	end := start + perPage
	if end > len(clients) {
		end = len(clients)
	}
	return clients[start:end]
}

// ReassignClients moves the selected clients of a seller to another active
// seller. Contracts, payments and commissions are not touched: only the client
// ownership (the creator recorded at registration) moves.
func (s *UserService) ReassignClients(ctx context.Context, originID, targetID uint, clientIDs []uint, actorID uint, reason string) (moved int64, remaining int64, err error) {
	if targetID == 0 || originID == targetID {
		return 0, 0, fmt.Errorf("el nuevo vendedor es requerido")
	}
	if len(clientIDs) == 0 {
		return 0, 0, fmt.Errorf("selecciona al menos un cliente")
	}

	origin, err := s.repo.FindByID(ctx, originID)
	if err != nil {
		return 0, 0, fmt.Errorf("vendedor origen no encontrado")
	}
	target, err := s.repo.FindByID(ctx, targetID)
	if err != nil {
		return 0, 0, fmt.Errorf("vendedor destino no encontrado")
	}
	if !target.IsSeller() {
		return 0, 0, fmt.Errorf("el destino debe ser un vendedor")
	}
	if !target.IsActive() {
		return 0, 0, fmt.Errorf("el vendedor destino no está activo")
	}

	owned, err := s.repo.FindClientsOwnedBy(ctx, originID, clientIDs)
	if err != nil {
		return 0, 0, err
	}
	if len(owned) == 0 {
		return 0, 0, fmt.Errorf("los clientes seleccionados ya no pertenecen a este vendedor")
	}

	ids := make([]uint, 0, len(owned))
	for i := range owned {
		ids = append(ids, owned[i].ID)
	}
	moved, err = s.repo.ReassignClients(ctx, ids, originID, targetID)
	if err != nil {
		return 0, 0, err
	}

	if s.auditSvc != nil {
		for i := range owned {
			detail := fmt.Sprintf("Cliente reasignado de %s a %s", origin.FullName, target.FullName)
			if trimmed := strings.TrimSpace(reason); trimmed != "" {
				detail += fmt.Sprintf(" · Motivo: %s", trimmed)
			}
			if logErr := s.auditSvc.Log(ctx, actorID, "REASSIGN", "User", owned[i].ID, detail, "", ""); logErr != nil {
				logIgnoredError("write client reassignment audit log", logErr)
			}
		}
	}

	counts, err := s.repo.CountAllClientsByCreator(ctx, []uint{originID})
	if err != nil {
		return moved, 0, nil
	}
	return moved, counts[originID], nil
}
