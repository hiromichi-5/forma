package usecase_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/infra/postgres"
	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/hiromichi-5/forma/backend/internal/testutil"
	"github.com/hiromichi-5/forma/backend/internal/usecase"
	"github.com/jackc/pgx/v5/pgxpool"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	ctx := context.Background()
	pool, cleanup := testutil.SetupPostgres(ctx)
	testPool = pool

	code := m.Run()

	cleanup()
	os.Exit(code)
}

func newUserRepo() repository.UserRepository { return postgres.NewUserRepository(testPool) }
func newSessionRepo() repository.SessionRepository {
	return postgres.NewSessionRepository(testPool)
}

func newEmailTokenRepo() repository.EmailVerificationTokenRepository {
	return postgres.NewEmailVerificationTokenRepository(testPool)
}

func newResetTokenRepo() repository.PasswordResetTokenRepository {
	return postgres.NewPasswordResetTokenRepository(testPool)
}

func newFormRepo() repository.FormRepository     { return postgres.NewFormRepository(testPool) }
func newMemberRepo() repository.MemberRepository { return postgres.NewMemberRepository(testPool) }
func newStatusRepo() repository.StatusRepository { return postgres.NewStatusRepository(testPool) }
func newTicketRepo() repository.TicketRepository { return postgres.NewTicketRepository(testPool) }
func newInviteRepo() repository.InviteRepository { return postgres.NewInviteRepository(testPool) }
func newNotificationRepo() repository.NotificationRepository {
	return postgres.NewNotificationRepository(testPool)
}

func newMessageRepo() repository.MessageRepository {
	return postgres.NewMessageRepository(testPool)
}

func newAuthorizer() *usecase.Authorizer { return usecase.NewAuthorizer(newMemberRepo()) }

func newAuthUseCase() *usecase.AuthUseCase {
	return newAuthUseCaseWith(&mockEmailSender{}, allowAllLimiter{})
}

func newAuthUseCaseWith(
	sender repository.EmailSender,
	limiter usecase.RateLimiter,
) *usecase.AuthUseCase {
	return usecase.NewAuthUseCase(
		newUserRepo(), newSessionRepo(), newEmailTokenRepo(), newResetTokenRepo(),
		postgres.NewAuthUoW(testPool),
		sender, limiter, "http://localhost:5173",
	)
}

func newProfileUseCase() *usecase.ProfileUseCase {
	return usecase.NewProfileUseCase(newUserRepo(), postgres.NewProfileUoW(testPool))
}

func newFormUseCase(fetcher repository.FormFetcher) *usecase.FormUseCase {
	return newFormUseCaseWithSyncer(fetcher, newSyncUseCase(fetcher))
}

func newFormUseCaseWithSyncer(
	fetcher repository.FormFetcher,
	syncer usecase.FormSyncer,
) *usecase.FormUseCase {
	return usecase.NewFormUseCase(
		newFormRepo(), newMemberRepo(), newStatusRepo(), newTicketRepo(), newAuthorizer(), fetcher,
		postgres.NewFormUoW(testPool),
		syncer,
	)
}

func newMemberUseCase() *usecase.MemberUseCase {
	return usecase.NewMemberUseCase(newMemberRepo(), newUserRepo(), newAuthorizer())
}

func newInviteUseCase() *usecase.InviteUseCase {
	return usecase.NewInviteUseCase(
		newInviteRepo(), newMemberRepo(), newUserRepo(), newAuthorizer(),
		postgres.NewInviteUoW(testPool),
		&mockEmailSender{}, "http://localhost:5173",
	)
}

func newStatusUseCase() *usecase.StatusUseCase {
	return usecase.NewStatusUseCase(
		newStatusRepo(), newTicketRepo(), newAuthorizer(),
		postgres.NewStatusUoW(testPool),
	)
}

func newTicketUseCase() *usecase.TicketUseCase {
	return newTicketUseCaseWithPublisher(&noopEventPublisher{})
}

func newTicketUseCaseWithPublisher(publisher usecase.EventPublisher) *usecase.TicketUseCase {
	return newTicketUseCaseWith(publisher, newNotificationUseCase(&mockEmailSender{}))
}

func newTicketUseCaseWith(
	publisher usecase.EventPublisher,
	notifier usecase.TicketNotifier,
) *usecase.TicketUseCase {
	return usecase.NewTicketUseCase(
		newTicketRepo(),
		newFormRepo(),
		newStatusRepo(),
		newMemberRepo(),
		newUserRepo(),
		newAuthorizer(),
		postgres.NewTicketUoW(testPool),
		publisher,
		notifier,
	)
}

func newNotificationUseCase(sender repository.EmailSender) *usecase.NotificationUseCase {
	return usecase.NewNotificationUseCase(
		newNotificationRepo(), newTicketRepo(), newFormRepo(), newStatusRepo(),
		newUserRepo(), newAuthorizer(),
		postgres.NewNotificationUoW(testPool),
		sender,
		testInboundDomain,
	)
}

const (
	testFromAddress   = "no-reply@forma.example.com"
	testInboundDomain = "reply.forma.example.com"
)

func newMessageUseCase(sender repository.EmailSender) *usecase.MessageUseCase {
	return newMessageUseCaseWith(sender, &mockInboundFetcher{})
}

func newMessageUseCaseWith(
	sender repository.EmailSender,
	fetcher repository.InboundEmailFetcher,
) *usecase.MessageUseCase {
	return newMessageUseCaseWithPublisher(sender, fetcher, &noopEventPublisher{})
}

func newMessageUseCaseWithPublisher(
	sender repository.EmailSender,
	fetcher repository.InboundEmailFetcher,
	publisher usecase.EventPublisher,
) *usecase.MessageUseCase {
	return usecase.NewMessageUseCase(
		newTicketRepo(), newFormRepo(), newUserRepo(), newMessageRepo(), newAuthorizer(),
		postgres.NewMessageUoW(testPool),
		sender,
		fetcher,
		publisher,
		usecase.MessageConfig{FromAddress: testFromAddress, InboundDomain: testInboundDomain},
	)
}

type mockInboundFetcher struct {
	emails map[string]repository.ReceivedEmail
	calls  int
}

func (m *mockInboundFetcher) GetReceivedEmail(
	_ context.Context,
	emailID string,
) (repository.ReceivedEmail, error) {
	m.calls++
	email, ok := m.emails[emailID]
	if !ok {
		return repository.ReceivedEmail{}, repository.ErrNotFound
	}
	return email, nil
}

func newSyncUseCase(fetcher repository.FormFetcher) *usecase.SyncUseCase {
	return usecase.NewSyncUseCase(
		newFormRepo(), newTicketRepo(), newStatusRepo(), newAuthorizer(), fetcher,
	)
}

type allowAllLimiter struct{}

func (allowAllLimiter) Allow(string) bool { return true }

type mockEmailSender struct {
	sendEmailFunc func(ctx context.Context, input repository.SendEmailInput) error
	sent          []repository.SendEmailInput
}

func (m *mockEmailSender) SendEmail(
	ctx context.Context,
	input repository.SendEmailInput,
) (repository.SendEmailResult, error) {
	m.sent = append(m.sent, input)
	if m.sendEmailFunc != nil {
		return repository.SendEmailResult{}, m.sendEmailFunc(ctx, input)
	}
	return repository.SendEmailResult{}, nil
}

func (m *mockEmailSender) lastToken(t *testing.T) string {
	t.Helper()
	if len(m.sent) == 0 {
		t.Fatal("no email sent")
	}
	return testutil.TokenFromEmail(t, m.sent[len(m.sent)-1])
}

type mockFormFetcher struct {
	getFormFunc       func(ctx context.Context, formID string) (*repository.GoogleForm, error)
	listResponsesFunc func(ctx context.Context, formID, filter, pageToken string) (*repository.GoogleFormResponsePage, error)
}

func (m *mockFormFetcher) GetForm(
	ctx context.Context,
	formID string,
) (*repository.GoogleForm, error) {
	if m.getFormFunc != nil {
		return m.getFormFunc(ctx, formID)
	}
	return nil, repository.ErrNotFound
}

func (m *mockFormFetcher) ListResponses(
	ctx context.Context,
	formID, filter, pageToken string,
) (*repository.GoogleFormResponsePage, error) {
	if m.listResponsesFunc != nil {
		return m.listResponsesFunc(ctx, formID, filter, pageToken)
	}
	return &repository.GoogleFormResponsePage{}, nil
}

type mockFormSyncer struct {
	syncFormOnceFunc func(ctx context.Context, formID, userID uuid.UUID) (int, time.Time, error)
}

func (m *mockFormSyncer) SyncFormOnce(
	ctx context.Context,
	formID, userID uuid.UUID,
) (int, time.Time, error) {
	if m.syncFormOnceFunc != nil {
		return m.syncFormOnceFunc(ctx, formID, userID)
	}
	return 0, time.Time{}, nil
}

func truncate(t *testing.T) {
	t.Helper()
	testutil.TruncateAll(t, context.Background(), testPool)
}

type noopEventPublisher struct{}

func (n *noopEventPublisher) Publish(_ context.Context, _ usecase.TicketEvent) error {
	return nil
}
