package usecase

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/entity"
	"github.com/hiromichi-5/forma/backend/internal/logger"
	"github.com/hiromichi-5/forma/backend/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

const (
	tokenTTL              = 24 * time.Hour
	sessionTTL            = 14 * 24 * time.Hour
	passwordResetCooldown = 5 * time.Minute
)

type RateLimiter interface {
	Allow(key string) bool
}

type AuthUseCase struct {
	userRepo        repository.UserRepository
	sessionRepo     repository.SessionRepository
	emailTokenRepo  repository.EmailVerificationTokenRepository
	resetTokenRepo  repository.PasswordResetTokenRepository
	uow             repository.UnitOfWork[repository.AuthRepos]
	emailSender     repository.EmailSender
	loginLimiter    RateLimiter
	frontendBaseURL string
	now             func() time.Time
	generateToken   func() (string, error)
}

func NewAuthUseCase(
	userRepo repository.UserRepository,
	sessionRepo repository.SessionRepository,
	emailTokenRepo repository.EmailVerificationTokenRepository,
	resetTokenRepo repository.PasswordResetTokenRepository,
	uow repository.UnitOfWork[repository.AuthRepos],
	emailSender repository.EmailSender,
	loginLimiter RateLimiter,
	frontendBaseURL string,
) *AuthUseCase {
	return &AuthUseCase{
		userRepo:        userRepo,
		sessionRepo:     sessionRepo,
		emailTokenRepo:  emailTokenRepo,
		resetTokenRepo:  resetTokenRepo,
		uow:             uow,
		emailSender:     emailSender,
		loginLimiter:    loginLimiter,
		frontendBaseURL: frontendBaseURL,
		now:             time.Now,
		generateToken:   defaultToken,
	}
}

func rateLimitKey(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func defaultToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)
	return strings.ToLower(token), nil
}

func (uc *AuthUseCase) Authenticate(
	ctx context.Context,
	email, password string,
) (entity.Session, error) {
	if email == "" || password == "" {
		return entity.Session{}, entity.NewError(entity.CodeValidation)
	}
	if !uc.loginLimiter.Allow(rateLimitKey(email)) {
		return entity.Session{}, entity.NewError(entity.CodeRateLimited)
	}

	user, err := uc.userRepo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return entity.Session{}, entity.NewError(entity.CodeInvalidCredentials)
		}
		return entity.Session{}, err
	}

	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return entity.Session{}, entity.NewError(entity.CodeInvalidCredentials)
	}

	if user.VerifiedAt == nil {
		return entity.Session{}, entity.NewError(entity.CodeEmailNotVerified)
	}

	token, err := uc.generateToken()
	if err != nil {
		return entity.Session{}, err
	}
	session, err := uc.sessionRepo.Create(ctx, entity.Session{
		ID:        uuid.New(),
		UserID:    user.ID,
		Token:     token,
		ExpiresAt: uc.now().Add(sessionTTL),
	})
	if err != nil {
		return entity.Session{}, err
	}

	logger.From(ctx).Info("user authenticated", "user_id", user.ID.String())

	return session, nil
}

func (uc *AuthUseCase) Signup(
	ctx context.Context,
	email, password, displayName string,
) (uuid.UUID, error) {
	if email == "" || password == "" || displayName == "" {
		return uuid.UUID{}, entity.NewError(entity.CodeValidation)
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return uuid.UUID{}, err
	}

	// 既存ユーザーが未認証の場合はパスワード・表示名を更新し、トークンを再発行する
	existing, err := uc.userRepo.GetByEmail(ctx, email)
	if err == nil {
		if existing.VerifiedAt != nil {
			return uuid.UUID{}, entity.NewError(entity.CodeConflict)
		}

		var tokenStr string
		if err := uc.uow.Do(ctx, func(repos repository.AuthRepos) error {
			if err := uc.updateUnverifiedUserTx(
				ctx,
				repos.User,
				existing.ID,
				string(hashed),
				displayName,
			); err != nil {
				return err
			}
			if err := repos.EmailVerificationToken.DeleteByUser(ctx, existing.ID); err != nil {
				return err
			}
			tokenStr, err = uc.issueEmailVerificationTokenTx(
				ctx,
				repos.EmailVerificationToken,
				existing.ID,
			)
			return err
		}); err != nil {
			return uuid.UUID{}, err
		}

		if err := uc.sendEmailVerification(ctx, email, tokenStr); err != nil {
			return uuid.UUID{}, err
		}

		logger.From(ctx).Info("user signed up (resend)", "user_id", existing.ID.String())

		return existing.ID, nil
	}
	if !errors.Is(err, repository.ErrNotFound) {
		return uuid.UUID{}, err
	}

	var (
		createdUserID uuid.UUID
		tokenStr      string
	)
	if err := uc.uow.Do(ctx, func(repos repository.AuthRepos) error {
		user, err := repos.User.Create(ctx, entity.User{
			ID:           uuid.New(),
			Email:        email,
			PasswordHash: string(hashed),
			DisplayName:  displayName,
		})
		if err != nil {
			if errors.Is(err, repository.ErrConflict) {
				return entity.NewError(entity.CodeConflict)
			}
			return err
		}
		createdUserID = user.ID

		tokenStr, err = uc.issueEmailVerificationTokenTx(ctx, repos.EmailVerificationToken, user.ID)
		return err
	}); err != nil {
		return uuid.UUID{}, err
	}

	if err := uc.sendEmailVerification(ctx, email, tokenStr); err != nil {
		return uuid.UUID{}, err
	}

	logger.From(ctx).Info("user signed up", "user_id", createdUserID.String())

	return createdUserID, nil
}

func (uc *AuthUseCase) Logout(ctx context.Context, sessionToken string) error {
	err := uc.sessionRepo.DeleteByToken(ctx, sessionToken)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return entity.NewError(entity.CodeInvalidSession)
		}
		return err
	}
	return nil
}

func (uc *AuthUseCase) VerifyEmail(ctx context.Context, token string) error {
	if token == "" {
		return entity.NewError(entity.CodeValidation)
	}

	t, err := uc.emailTokenRepo.GetByToken(ctx, token)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return entity.NewError(entity.CodeTokenNotFound)
		}
		return err
	}

	if err := uc.uow.Do(ctx, func(repos repository.AuthRepos) error {
		if err := repos.EmailVerificationToken.Use(ctx, t.ID); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return entity.NewError(entity.CodeTokenNotFound)
			}
			return err
		}
		if err := repos.User.SetVerifiedAt(ctx, t.UserID, uc.now()); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return entity.NewError(entity.CodeUserNotFound)
			}
			return err
		}
		return nil
	}); err != nil {
		return err
	}

	logger.From(ctx).Info("email verified", "user_id", t.UserID.String())

	return nil
}

func (uc *AuthUseCase) ResendEmailVerification(ctx context.Context, email string) error {
	if email == "" {
		return entity.NewError(entity.CodeValidation)
	}

	user, err := uc.userRepo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil
		}
		return err
	}

	if user.VerifiedAt != nil {
		return nil
	}

	var tokenStr string
	if err := uc.uow.Do(ctx, func(repos repository.AuthRepos) error {
		if err := repos.EmailVerificationToken.DeleteByUser(ctx, user.ID); err != nil {
			return err
		}
		tokenStr, err = uc.issueEmailVerificationTokenTx(ctx, repos.EmailVerificationToken, user.ID)
		return err
	}); err != nil {
		return err
	}

	if err := uc.sendEmailVerification(ctx, email, tokenStr); err != nil {
		return err
	}

	logger.From(ctx).Info("email verification resent", "user_id", user.ID.String())

	return nil
}

func (uc *AuthUseCase) RequestPasswordReset(ctx context.Context, email string) error {
	if email == "" {
		return entity.NewError(entity.CodeValidation)
	}

	user, err := uc.userRepo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil
		}
		return err
	}

	// 直前に発行したトークンがあれば送信しない。
	// エラーにするとユーザーの存在が応答から分かってしまうため、存在しない場合と同じく成功として扱う。
	latest, err := uc.resetTokenRepo.GetLatestByUser(ctx, user.ID)
	if err == nil && uc.now().Sub(latest.CreatedAt) < passwordResetCooldown {
		logger.From(ctx).Info("password reset skipped (cooldown)", "user_id", user.ID.String())
		return nil
	}
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return err
	}

	var tokenStr string
	if err := uc.uow.Do(ctx, func(repos repository.AuthRepos) error {
		if err := repos.PasswordResetToken.DeleteByUser(ctx, user.ID); err != nil {
			return err
		}
		tokenStr, err = uc.issuePasswordResetTokenTx(ctx, repos.PasswordResetToken, user.ID)
		return err
	}); err != nil {
		return err
	}

	resetURL := uc.frontendBaseURL + "/password-reset/confirm?token=" + tokenStr
	if _, err := uc.emailSender.SendEmail(ctx, repository.SendEmailInput{
		To:           []string{email},
		TemplateName: repository.TemplatePasswordReset,
		TemplateData: map[string]string{"reset_url": resetURL},
	}); err != nil {
		return err
	}

	logger.From(ctx).Info("password reset requested", "user_id", user.ID.String())

	return nil
}

func (uc *AuthUseCase) ConfirmPasswordReset(ctx context.Context, token, newPassword string) error {
	if token == "" || newPassword == "" {
		return entity.NewError(entity.CodeValidation)
	}
	if len(newPassword) < 8 {
		return entity.NewError(entity.CodeValidation)
	}

	t, err := uc.resetTokenRepo.GetByToken(ctx, token)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return entity.NewError(entity.CodeTokenNotFound)
		}
		return err
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if err := uc.uow.Do(ctx, func(repos repository.AuthRepos) error {
		if err := repos.PasswordResetToken.Use(ctx, t.ID); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return entity.NewError(entity.CodeTokenNotFound)
			}
			return err
		}
		if err := repos.User.UpdatePasswordHash(ctx, t.UserID, string(hashed)); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return entity.NewError(entity.CodeUserNotFound)
			}
			return err
		}
		if err := repos.Session.DeleteByUser(ctx, t.UserID); err != nil {
			return err
		}
		return repos.PasswordResetToken.DeleteByUser(ctx, t.UserID)
	}); err != nil {
		return err
	}

	logger.From(ctx).Info("password reset completed", "user_id", t.UserID.String())

	return nil
}

func (uc *AuthUseCase) sendEmailVerification(ctx context.Context, email, token string) error {
	verifyURL := uc.frontendBaseURL + "/verify-email?token=" + token
	_, err := uc.emailSender.SendEmail(ctx, repository.SendEmailInput{
		To:           []string{email},
		TemplateName: repository.TemplateEmailVerification,
		TemplateData: map[string]string{"verify_url": verifyURL},
	})
	return err
}

func (uc *AuthUseCase) updateUnverifiedUserTx(
	ctx context.Context,
	userRepo repository.UserRepository,
	userID uuid.UUID,
	passwordHash, displayName string,
) error {
	if err := userRepo.UpdatePasswordHash(ctx, userID, passwordHash); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return entity.NewError(entity.CodeUserNotFound)
		}
		return err
	}
	if _, err := userRepo.UpdateDisplayName(ctx, userID, displayName); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return entity.NewError(entity.CodeUserNotFound)
		}
		return err
	}
	return nil
}

func (uc *AuthUseCase) issueEmailVerificationTokenTx(
	ctx context.Context,
	tokenRepo repository.EmailVerificationTokenRepository,
	userID uuid.UUID,
) (string, error) {
	token, err := uc.generateToken()
	if err != nil {
		return "", err
	}
	_, err = tokenRepo.Create(ctx, entity.EmailVerificationToken{
		ID:        uuid.New(),
		UserID:    userID,
		Token:     token,
		ExpiresAt: uc.now().Add(tokenTTL),
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (uc *AuthUseCase) issuePasswordResetTokenTx(
	ctx context.Context,
	tokenRepo repository.PasswordResetTokenRepository,
	userID uuid.UUID,
) (string, error) {
	token, err := uc.generateToken()
	if err != nil {
		return "", err
	}
	_, err = tokenRepo.Create(ctx, entity.PasswordResetToken{
		ID:        uuid.New(),
		UserID:    userID,
		Token:     token,
		ExpiresAt: uc.now().Add(tokenTTL),
	})
	if err != nil {
		return "", err
	}
	return token, nil
}
