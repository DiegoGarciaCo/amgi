// Package groups owns study groups: creating, joining with an invite code,
// leaving, ownership hand-off and membership checks.
package groups

import (
	"context"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/auth"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
)

// MaxMembers keeps groups friend-sized (and leaderboards readable).
const MaxMembers = 50

// MaxGroupsPerUser stops runaway group creation from one account.
const MaxGroupsPerUser = 20

// Service is the group rules over the shared pool.
type Service struct {
	Pool *pgxpool.Pool
	DB   *database.Queries
	Log  *slog.Logger

	// Hooks let later phases react to membership changes (activity feed). nil is fine.
	OnJoin  func(ctx context.Context, q *database.Queries, groupID, userID uuid.UUID) error
	OnLeave func(ctx context.Context, q *database.Queries, groupID, userID uuid.UUID) error
}

func New(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{Pool: pool, DB: database.New(pool), Log: log}
}

// Member is a group member as the app shows them.
type Member struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"display_name"`
	Emoji    string    `json:"emoji"`
	Role     string    `json:"role"`
	JoinedAt string    `json:"joined_at"`
	Timezone string    `json:"-"`
	Rollover int16     `json:"-"`
}

// Detail is a group with its members.
type Detail struct {
	database.Group
	MyRole  string   `json:"my_role"`
	Members []Member `json:"members"`
}

// Name rules shared by groups and display names.
func cleanName(s string, max int, what string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	n := utf8.RuneCountInString(s)
	if n == 0 || n > max {
		return "", apperr.BadRequest("%s must be 1-%d characters", what, max)
	}
	return s, nil
}

// CleanDisplayName validates a person's display name.
func CleanDisplayName(s string) (string, error) { return cleanName(s, 40, "display_name") }

// CleanEmoji validates an emoji (or short symbol) field.
func CleanEmoji(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n == 0 || n > 16 {
		return "", apperr.BadRequest("emoji must be 1-16 characters")
	}
	return s, nil
}

// Create makes a group owned by user, in the user's time zone.
func (s *Service) Create(ctx context.Context, user database.User, name, emoji string) (database.Group, error) {
	name, err := cleanName(name, 60, "name")
	if err != nil {
		return database.Group{}, err
	}
	if emoji == "" {
		emoji = "📚"
	}
	if emoji, err = CleanEmoji(emoji); err != nil {
		return database.Group{}, err
	}
	var g database.Group
	err = dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.DB.WithTx(tx)
		mine, err := q.ListUserGroups(ctx, user.ID)
		if err != nil {
			return err
		}
		if len(mine) >= MaxGroupsPerUser {
			return apperr.Conflict("you're already in %d groups", MaxGroupsPerUser)
		}
		for range 5 { // invite codes are random; retry the rare collision
			g, err = q.CreateGroup(ctx, database.CreateGroupParams{
				Name: name, Emoji: emoji, OwnerID: user.ID,
				InviteCode: auth.NewInviteCode(), Timezone: user.Timezone,
			})
			if !dbx.IsUniqueViolation(err) {
				break
			}
		}
		if err != nil {
			return err
		}
		if err := q.AddGroupMember(ctx, database.AddGroupMemberParams{GroupID: g.ID, UserID: user.ID, Role: "owner"}); err != nil {
			return err
		}
		return s.hook(ctx, q, s.OnJoin, g.ID, user.ID)
	})
	return g, err
}

func (s *Service) hook(ctx context.Context, q *database.Queries, fn func(context.Context, *database.Queries, uuid.UUID, uuid.UUID) error, g, u uuid.UUID) error {
	if fn == nil {
		return nil
	}
	return fn(ctx, q, g, u)
}

// Join adds user to the group with this invite code. Joining twice is a no-op.
func (s *Service) Join(ctx context.Context, user database.User, code string) (database.Group, error) {
	code = auth.NormalizeInviteCode(code)
	if code == "" {
		return database.Group{}, apperr.BadRequest("invite code is required")
	}
	var g database.Group
	err := dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.DB.WithTx(tx)
		var err error
		g, err = q.GetGroupByInviteCode(ctx, code)
		if dbx.IsNoRows(err) {
			return apperr.NotFound("no group has that invite code")
		}
		if err != nil {
			return err
		}
		if _, err := q.GetGroupMember(ctx, database.GetGroupMemberParams{GroupID: g.ID, UserID: user.ID}); err == nil {
			return nil
		} else if !dbx.IsNoRows(err) {
			return err
		}
		// Serialize joins per group so the member cap holds.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM groups WHERE id = $1 FOR UPDATE`, g.ID); err != nil {
			return err
		}
		n, err := q.CountGroupMembers(ctx, g.ID)
		if err != nil {
			return err
		}
		if n >= MaxMembers {
			return apperr.Conflict("this group is full (%d members)", MaxMembers)
		}
		mine, err := q.ListUserGroups(ctx, user.ID)
		if err != nil {
			return err
		}
		if len(mine) >= MaxGroupsPerUser {
			return apperr.Conflict("you're already in %d groups", MaxGroupsPerUser)
		}
		if err := q.AddGroupMember(ctx, database.AddGroupMemberParams{GroupID: g.ID, UserID: user.ID, Role: "member"}); err != nil {
			return err
		}
		return s.hook(ctx, q, s.OnJoin, g.ID, user.ID)
	})
	return g, err
}

// Role returns the user's role in the group. Non-members get NotFound, so a
// group's existence isn't revealed to outsiders.
func (s *Service) Role(ctx context.Context, groupID, userID uuid.UUID) (string, error) {
	m, err := s.DB.GetGroupMember(ctx, database.GetGroupMemberParams{GroupID: groupID, UserID: userID})
	if dbx.IsNoRows(err) {
		return "", apperr.NotFound("group not found")
	}
	if err != nil {
		return "", err
	}
	return m.Role, nil
}

// RequireOwner fails unless user owns the group.
func (s *Service) RequireOwner(ctx context.Context, groupID, userID uuid.UUID) error {
	role, err := s.Role(ctx, groupID, userID)
	if err != nil {
		return err
	}
	if role != "owner" {
		return apperr.Forbidden("only the group owner can do that")
	}
	return nil
}

// Members lists a group's members, oldest first.
func (s *Service) Members(ctx context.Context, groupID uuid.UUID) ([]Member, error) {
	rows, err := s.DB.ListGroupMembers(ctx, groupID)
	if err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(rows))
	for _, r := range rows {
		out = append(out, Member{
			ID: r.ID, Name: r.DisplayName, Emoji: r.Emoji, Role: r.Role,
			JoinedAt: r.JoinedAt.UTC().Format("2006-01-02T15:04:05Z"),
			Timezone: r.Timezone, Rollover: r.DayRolloverHour,
		})
	}
	return out, nil
}

// Detail returns the group and its members, for a member.
func (s *Service) Detail(ctx context.Context, groupID, userID uuid.UUID) (Detail, error) {
	role, err := s.Role(ctx, groupID, userID)
	if err != nil {
		return Detail{}, err
	}
	g, err := s.DB.GetGroup(ctx, groupID)
	if err != nil {
		return Detail{}, err
	}
	members, err := s.Members(ctx, groupID)
	if err != nil {
		return Detail{}, err
	}
	return Detail{Group: g, MyRole: role, Members: members}, nil
}

// Update renames or re-emojis a group (owner only).
func (s *Service) Update(ctx context.Context, groupID, userID uuid.UUID, name, emoji *string) (database.Group, error) {
	if err := s.RequireOwner(ctx, groupID, userID); err != nil {
		return database.Group{}, err
	}
	p := database.UpdateGroupParams{ID: groupID}
	if name != nil {
		n, err := cleanName(*name, 60, "name")
		if err != nil {
			return database.Group{}, err
		}
		p.Name = &n
	}
	if emoji != nil {
		e, err := CleanEmoji(*emoji)
		if err != nil {
			return database.Group{}, err
		}
		p.Emoji = &e
	}
	return s.DB.UpdateGroup(ctx, p)
}

// RotateInvite replaces the invite code (owner only); the old one stops working.
func (s *Service) RotateInvite(ctx context.Context, groupID, userID uuid.UUID) (database.Group, error) {
	if err := s.RequireOwner(ctx, groupID, userID); err != nil {
		return database.Group{}, err
	}
	var g database.Group
	var err error
	for range 5 {
		g, err = s.DB.SetGroupInviteCode(ctx, database.SetGroupInviteCodeParams{ID: groupID, InviteCode: auth.NewInviteCode()})
		if !dbx.IsUniqueViolation(err) {
			break
		}
	}
	return g, err
}

// Delete removes the group for everyone (owner only).
func (s *Service) Delete(ctx context.Context, groupID, userID uuid.UUID) error {
	if err := s.RequireOwner(ctx, groupID, userID); err != nil {
		return err
	}
	return s.DB.DeleteGroup(ctx, groupID)
}

// Leave takes user out of the group, handing ownership on (or deleting an empty group).
func (s *Service) Leave(ctx context.Context, groupID, userID uuid.UUID) error {
	if _, err := s.Role(ctx, groupID, userID); err != nil {
		return err
	}
	return dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		return s.leave(ctx, tx, groupID, userID)
	})
}

func (s *Service) leave(ctx context.Context, tx pgx.Tx, groupID, userID uuid.UUID) error {
	q := s.DB.WithTx(tx)
	g, err := q.GetGroup(ctx, groupID)
	if err != nil {
		return err
	}
	if g.OwnerID == userID {
		next, err := q.NextOwnerCandidate(ctx, database.NextOwnerCandidateParams{GroupID: groupID, UserID: userID})
		if dbx.IsNoRows(err) {
			return q.DeleteGroup(ctx, groupID) // last one out
		}
		if err != nil {
			return err
		}
		if err := q.SetGroupOwner(ctx, database.SetGroupOwnerParams{ID: groupID, OwnerID: next}); err != nil {
			return err
		}
		if err := q.SetMemberRole(ctx, database.SetMemberRoleParams{GroupID: groupID, UserID: next, Role: "owner"}); err != nil {
			return err
		}
	}
	if _, err := q.RemoveGroupMember(ctx, database.RemoveGroupMemberParams{GroupID: groupID, UserID: userID}); err != nil {
		return err
	}
	return s.hook(ctx, q, s.OnLeave, groupID, userID)
}

// Remove lets the owner take someone else out of the group.
func (s *Service) Remove(ctx context.Context, groupID, ownerID, targetID uuid.UUID) error {
	if err := s.RequireOwner(ctx, groupID, ownerID); err != nil {
		return err
	}
	if ownerID == targetID {
		return apperr.BadRequest("use leave to remove yourself")
	}
	return dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.DB.WithTx(tx)
		n, err := q.RemoveGroupMember(ctx, database.RemoveGroupMemberParams{GroupID: groupID, UserID: targetID})
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.NotFound("that person isn't in this group")
		}
		return s.hook(ctx, q, s.OnLeave, groupID, targetID)
	})
}

// LeaveAll takes the user out of every group (account deletion), inside tx.
func (s *Service) LeaveAll(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	mine, err := s.DB.WithTx(tx).ListUserGroups(ctx, userID)
	if err != nil {
		return err
	}
	for _, g := range mine {
		if err := s.leave(ctx, tx, g.ID, userID); err != nil {
			return err
		}
	}
	return nil
}
