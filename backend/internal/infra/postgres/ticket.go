package postgres

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/entity"
	db "github.com/hiromichi-5/forma/backend/internal/infra/db"
	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ repository.TicketRepository = (*TicketRepository)(nil)

type TicketRepository struct {
	q *db.Queries
}

func NewTicketRepository(pool *pgxpool.Pool) *TicketRepository {
	return &TicketRepository{q: db.New(pool)}
}

func (r *TicketRepository) Create(ctx context.Context, ticket entity.Ticket) (bool, error) {
	n, err := r.q.CreateTicket(ctx, db.CreateTicketParams{
		ID:              toUUID(ticket.ID),
		FormID:          toUUID(ticket.FormID),
		ResponseID:      ticket.ResponseID,
		RespondentEmail: toTextPtr(ticket.RespondentEmail),
		Answers:         ticket.Answers,
		StatusID:        toUUID(ticket.StatusID),
		AssigneeID:      toNullUUID(ticket.AssigneeID),
		Priority:        string(ticket.Priority),
		SubmittedAt:     toTimestamptz(ticket.SubmittedAt),
		ReplyToken:      ticket.ReplyToken,
	})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (r *TicketRepository) GetByID(ctx context.Context, id uuid.UUID) (entity.Ticket, error) {
	row, err := r.q.GetTicket(ctx, toUUID(id))
	if err != nil {
		return entity.Ticket{}, repoError(err)
	}
	return toTicket(row), nil
}

func (r *TicketRepository) GetByReplyToken(
	ctx context.Context,
	token string,
) (entity.Ticket, error) {
	row, err := r.q.GetTicketByReplyToken(ctx, token)
	if err != nil {
		return entity.Ticket{}, repoError(err)
	}
	return toTicket(row), nil
}

func (r *TicketRepository) List(
	ctx context.Context,
	filter repository.TicketFilter,
	after *repository.TicketCursor,
	limit int,
) ([]entity.Ticket, error) {
	statusIDs := make([]pgtype.UUID, len(filter.StatusIDs))
	for i, id := range filter.StatusIDs {
		statusIDs[i] = toUUID(id)
	}
	params := db.ListTicketsParams{
		FormID:       toUUID(filter.FormID),
		StatusIds:    statusIDs,
		EmailPattern: toContainsPattern(filter.EmailQuery),
		RowLimit:     int32(limit), //nolint:gosec // usecase が上限を検証済み
	}
	if after != nil {
		params.CursorSubmittedAt = toTimestamptz(after.SubmittedAt)
		params.CursorID = toUUID(after.ID)
	}

	rows, err := r.q.ListTickets(ctx, params)
	if err != nil {
		return nil, err
	}
	result := make([]entity.Ticket, len(rows))
	for i, row := range rows {
		result[i] = toTicket(row)
	}
	return result, nil
}

func (r *TicketRepository) CountGroupByStatus(
	ctx context.Context,
	formID uuid.UUID,
	emailQuery *string,
) (map[uuid.UUID]int64, error) {
	rows, err := r.q.CountTicketsGroupByStatus(ctx, db.CountTicketsGroupByStatusParams{
		FormID:       toUUID(formID),
		EmailPattern: toContainsPattern(emailQuery),
	})
	if err != nil {
		return nil, err
	}
	result := make(map[uuid.UUID]int64, len(rows))
	for _, row := range rows {
		result[fromUUID(row.StatusID)] = row.Count
	}
	return result, nil
}

func (r *TicketRepository) SummarizeByForms(
	ctx context.Context,
	formIDs []uuid.UUID,
) (map[uuid.UUID]repository.TicketStats, error) {
	ids := make([]pgtype.UUID, len(formIDs))
	for i, id := range formIDs {
		ids[i] = toUUID(id)
	}
	rows, err := r.q.SummarizeTicketsByForms(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make(map[uuid.UUID]repository.TicketStats, len(rows))
	for _, row := range rows {
		result[fromUUID(row.FormID)] = repository.TicketStats{
			Count:             row.TicketCount,
			LatestSubmittedAt: fromTimestamptz(row.LatestSubmittedAt),
		}
	}
	return result, nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// toContainsPattern は部分一致の ILIKE パターンを作る。入力中の % と _ はワイルドカードとして扱わない。
func toContainsPattern(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: "%" + likeEscaper.Replace(*s) + "%", Valid: true}
}

func (r *TicketRepository) Save(ctx context.Context, ticket entity.Ticket) error {
	n, err := r.q.UpdateTicket(ctx, db.UpdateTicketParams{
		ID:         toUUID(ticket.ID),
		StatusID:   toUUID(ticket.StatusID),
		AssigneeID: toNullUUID(ticket.AssigneeID),
		Priority:   string(ticket.Priority),
		Memo:       ticket.Memo,
		Version:    ticket.Version,
	})
	if err != nil {
		return repoError(err)
	}
	if n == 0 {
		return repository.ErrConflict
	}
	return nil
}

func (r *TicketRepository) CreateHistory(
	ctx context.Context,
	history entity.TicketHistory,
) (entity.TicketHistory, error) {
	row, err := r.q.CreateTicketHistory(ctx, db.CreateTicketHistoryParams{
		ID:            toUUID(history.ID),
		TicketID:      toUUID(history.TicketID),
		ChangedBy:     toNullUUID(history.ChangedBy),
		ChangedByName: history.ChangedByName,
		FieldName:     string(history.FieldName),
		OldValue:      toTextPtr(history.OldValue),
		NewValue:      toTextPtr(history.NewValue),
	})
	if err != nil {
		return entity.TicketHistory{}, err
	}
	return toTicketHistory(row), nil
}

func (r *TicketRepository) ListHistories(
	ctx context.Context,
	ticketID uuid.UUID,
) ([]entity.TicketHistory, error) {
	rows, err := r.q.ListTicketHistoriesByTicket(ctx, toUUID(ticketID))
	if err != nil {
		return nil, err
	}
	result := make([]entity.TicketHistory, len(rows))
	for i, row := range rows {
		result[i] = toTicketHistory(row)
	}
	return result, nil
}

func (r *TicketRepository) CountByStatus(ctx context.Context, statusID uuid.UUID) (int64, error) {
	return r.q.CountTicketsByStatus(ctx, toUUID(statusID))
}

func (r *TicketRepository) SetAwaitingReply(
	ctx context.Context,
	id uuid.UUID,
	awaiting bool,
) (bool, error) {
	n, err := r.q.SetTicketAwaitingReply(ctx, db.SetTicketAwaitingReplyParams{
		ID:            toUUID(id),
		AwaitingReply: awaiting,
	})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func toTicket(row db.Ticket) entity.Ticket {
	return entity.Ticket{
		ID:              fromUUID(row.ID),
		FormID:          fromUUID(row.FormID),
		ResponseID:      row.ResponseID,
		RespondentEmail: fromTextPtr(row.RespondentEmail),
		Answers:         row.Answers,
		StatusID:        fromUUID(row.StatusID),
		AssigneeID:      fromNullUUID(row.AssigneeID),
		Priority:        entity.Priority(row.Priority),
		SubmittedAt:     fromTimestamptz(row.SubmittedAt),
		CreatedAt:       fromTimestamptz(row.CreatedAt),
		UpdatedAt:       fromTimestamptz(row.UpdatedAt),
		Version:         row.Version,
		Memo:            row.Memo,
		ReplyToken:      row.ReplyToken,
		AwaitingReply:   row.AwaitingReply,
	}
}

func toTicketHistory(row db.TicketHistory) entity.TicketHistory {
	return entity.TicketHistory{
		ID:            fromUUID(row.ID),
		TicketID:      fromUUID(row.TicketID),
		ChangedBy:     fromNullUUID(row.ChangedBy),
		ChangedByName: row.ChangedByName,
		FieldName:     entity.TicketField(row.FieldName),
		OldValue:      fromTextPtr(row.OldValue),
		NewValue:      fromTextPtr(row.NewValue),
		CreatedAt:     fromTimestamptz(row.CreatedAt),
	}
}
