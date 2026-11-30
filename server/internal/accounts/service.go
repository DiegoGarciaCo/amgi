// Package accounts signs people in (Sign in with Apple, or a dev key on the
// simulator), resolves bearer tokens, edits profiles and deletes accounts.
package accounts

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/auth"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
	"github.com/DiegoGarciaCo/amgi/server/internal/groups"
)

// SessionTTL is how long a token lives without use; every use extends it.
const SessionTTL = 180 * 24 * time.Hour

// ErrUnauthorized means the bearer token is missing, unknown or expired.
var ErrUnauthorized = errors.New("unauthorized")

// Verifier checks Apple identity tokens (auth.AppleVerifier in production).
type Verifier interface {
	Verify(ctx context.Context, token string) (auth.AppleIdentity, error)
}

type Service struct {
	Pool   *pgxpool.Pool
	DB     *database.Queries
	Groups *groups.Service
	Apple  Verifier // nil disables Apple sign-in
	DevOK  bool     // accept dev keys (simulator, tests); never in production
	Log    *slog.Logger

	// Phase 6: new accounts must accept the terms (App Review, user content) and,
	// when AccessCode is set, know the organization's access code (an unlisted
	// app's link can travel; the code keeps the server to the church).
	RequireTerms bool
	AccessCode   string
}

// Profile is what the app sends when signing in or editing the profile.
type Profile struct {
	DisplayName *string `json:"display_name"`
	Emoji       *string `json:"emoji"`
	Timezone    *string `json:"timezone"`
	Rollover    *int16  `json:"day_rollover_hour"`
	// Phase 3: let groupmates see which words you're struggling with (opt-in since Phase 5).
	ShareStruggles *bool `json:"share_struggles"`
	// Phase 6, sign-in only: agreement to the terms, and the organization's access code.
	AcceptTerms *bool   `json:"accept_terms"`
	AccessCode  *string `json:"access_code"`
}

// SignInResult is a fresh session.
type SignInResult struct {
	Token string        `json:"token"`
	User  database.User `json:"user"`
	IsNew bool          `json:"is_new"`
}

// SignInApple verifies an identity token and returns a session, creating the
// account on first sign-in.
func (s *Service) SignInApple(ctx context.Context, identityToken string, p Profile, device string) (SignInResult, error) {
	if s.Apple == nil {
		return SignInResult{}, apperr.BadRequest("Sign in with Apple is not configured on this server")
	}
	id, err := s.Apple.Verify(ctx, strings.TrimSpace(identityToken))
	if errors.Is(err, auth.ErrInvalidToken) {
		return SignInResult{}, apperr.BadRequest("%s", err.Error())
	}
	if err != nil {
		return SignInResult{}, err
	}
	return s.signIn(ctx, func(q *database.Queries) (database.User, error) { return q.GetUserByAppleSub(ctx, &id.Subject) },
		database.CreateUserParams{AppleSub: &id.Subject}, p, device)
}

// SignInDev signs in with a free-form key. Only when DevOK.
func (s *Service) SignInDev(ctx context.Context, key string, p Profile, device string) (SignInResult, error) {
	if !s.DevOK {
		return SignInResult{}, apperr.NotFound("not found")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return SignInResult{}, apperr.BadRequest("dev_key is required")
	}
	return s.signIn(ctx, func(q *database.Queries) (database.User, error) { return q.GetUserByDevKey(ctx, &key) },
		database.CreateUserParams{DevKey: &key}, p, device)
}

func (s *Service) signIn(ctx context.Context, find func(*database.Queries) (database.User, error),
	create database.CreateUserParams, p Profile, device string) (SignInResult, error) {
	var res SignInResult
	err := dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.DB.WithTx(tx)
		u, err := find(q)
		switch {
		case dbx.IsNoRows(err):
			if err := s.checkNewAccount(p); err != nil {
				return err
			}
			create.DisplayName, create.Emoji, create.Timezone, create.DayRolloverHour = "Me", "🙂", "America/Chicago", 4
			if err := applyProfile(&create, p); err != nil {
				return err
			}
			if u, err = q.CreateUser(ctx, create); err != nil {
				return err
			}
			res.IsNew = true
		case err != nil:
			return err
		default:
			// Returning user: keep their profile, but follow the phone's time zone.
			if p.Timezone != nil {
				if err := validTZ(*p.Timezone); err == nil {
					if u, err = q.UpdateUser(ctx, database.UpdateUserParams{ID: u.ID, Timezone: p.Timezone}); err != nil {
						return err
					}
				}
			}
		}
		if p.AcceptTerms != nil && *p.AcceptTerms && u.TermsAcceptedAt == nil {
			if u, err = q.AcceptTerms(ctx, u.ID); err != nil {
				return err
			}
		}
		token, hash := auth.NewSessionToken()
		if len(device) > 80 {
			device = device[:80]
		}
		if _, err := q.CreateSession(ctx, database.CreateSessionParams{
			UserID: u.ID, TokenHash: hash, DeviceName: device, ExpiresAt: time.Now().Add(SessionTTL),
		}); err != nil {
			return err
		}
		res.Token, res.User = token, u
		return nil
	})
	return res, err
}

// checkNewAccount enforces the sign-up rules for a first sign-in.
func (s *Service) checkNewAccount(p Profile) error {
	if s.AccessCode != "" {
		given := ""
		if p.AccessCode != nil {
			given = *p.AccessCode
		}
		if subtle.ConstantTimeCompare([]byte(normalizeCode(given)), []byte(normalizeCode(s.AccessCode))) != 1 {
			return apperr.Forbidden("that access code isn't right; ask your group leader for it")
		}
	}
	if s.RequireTerms && (p.AcceptTerms == nil || !*p.AcceptTerms) {
		return apperr.BadRequest("please accept the terms and community guidelines to create an account")
	}
	return nil
}

func normalizeCode(c string) string {
	return strings.ToUpper(strings.Join(strings.Fields(c), ""))
}

// AcceptTerms records agreement for an existing account.
func (s *Service) AcceptTerms(ctx context.Context, userID uuid.UUID) (database.User, error) {
	return s.DB.AcceptTerms(ctx, userID)
}

func applyProfile(c *database.CreateUserParams, p Profile) error {
	if p.DisplayName != nil {
		n, err := groups.CleanDisplayName(*p.DisplayName)
		if err != nil {
			return err
		}
		c.DisplayName = n
	}
	if p.Emoji != nil {
		e, err := groups.CleanEmoji(*p.Emoji)
		if err != nil {
			return err
		}
		c.Emoji = e
	}
	if p.Timezone != nil {
		if err := validTZ(*p.Timezone); err != nil {
			return err
		}
		c.Timezone = *p.Timezone
	}
	if p.Rollover != nil {
		if *p.Rollover < 0 || *p.Rollover > 23 {
			return apperr.BadRequest("day_rollover_hour must be 0-23")
		}
		c.DayRolloverHour = *p.Rollover
	}
	return nil
}

func validTZ(tz string) error {
	if tz == "" || tz == "Local" {
		return apperr.BadRequest("timezone must be an IANA name like America/Chicago")
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return apperr.BadRequest("unknown timezone %q", tz)
	}
	return nil
}

// Authenticate resolves a bearer token to its user.
func (s *Service) Authenticate(ctx context.Context, token string) (database.User, error) {
	if !strings.HasPrefix(token, auth.TokenPrefix) {
		return database.User{}, ErrUnauthorized
	}
	hash := auth.HashToken(token)
	u, err := s.DB.SessionUser(ctx, hash)
	if dbx.IsNoRows(err) {
		return database.User{}, ErrUnauthorized
	}
	if err != nil {
		return database.User{}, err
	}
	if err := s.DB.TouchSession(ctx, database.TouchSessionParams{TokenHash: hash, Extend: dbx.Interval(SessionTTL)}); err != nil {
		s.Log.Warn("touch session", "err", err)
	}
	return u, nil
}

// SignOut ends the session behind token.
func (s *Service) SignOut(ctx context.Context, token string) error {
	return s.DB.DeleteSession(ctx, auth.HashToken(token))
}

// Update edits the profile; unset fields stay.
func (s *Service) Update(ctx context.Context, userID database.User, p Profile) (database.User, error) {
	up := database.UpdateUserParams{ID: userID.ID}
	if p.DisplayName != nil {
		n, err := groups.CleanDisplayName(*p.DisplayName)
		if err != nil {
			return database.User{}, err
		}
		up.DisplayName = &n
	}
	if p.Emoji != nil {
		e, err := groups.CleanEmoji(*p.Emoji)
		if err != nil {
			return database.User{}, err
		}
		up.Emoji = &e
	}
	if p.Timezone != nil {
		if err := validTZ(*p.Timezone); err != nil {
			return database.User{}, err
		}
		up.Timezone = p.Timezone
	}
	if p.Rollover != nil {
		if *p.Rollover < 0 || *p.Rollover > 23 {
			return database.User{}, apperr.BadRequest("day_rollover_hour must be 0-23")
		}
		up.DayRolloverHour = p.Rollover
	}
	u, err := s.DB.UpdateUser(ctx, up)
	if err != nil || p.ShareStruggles == nil {
		return u, err
	}
	return s.DB.SetShareStruggles(ctx, database.SetShareStrugglesParams{ID: u.ID, ShareStruggles: *p.ShareStruggles})
}

// Delete removes the account and everything hanging off it. Groups the person
// owned pass to their longest-standing member, or disappear if empty.
func (s *Service) Delete(ctx context.Context, user database.User) error {
	return dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := s.Groups.LeaveAll(ctx, tx, user.ID); err != nil {
			return err
		}
		return s.DB.WithTx(tx).DeleteUser(ctx, user.ID)
	})
}
