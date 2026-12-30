package api

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/sso"
	"github.com/kanggu12/dcimsum/internal/store"
)

// NewUserBody is a user to add.
type NewUserBody struct {
	Username    string `json:"username" minLength:"1" maxLength:"100" pattern:"^[A-Za-z0-9._@-]+$" doc:"Letters, digits and . _ @ - only, so that it can be typed anywhere."`
	DisplayName string `json:"display_name,omitempty" maxLength:"100"`
	Password    string `json:"password" minLength:"1" maxLength:"1024" writeOnly:"true"`
	Role        string `json:"role" enum:"viewer,operator,admin"`
	Locale      string `json:"locale,omitempty" enum:",en,ko"`
	UserWhere
}

// UserWhere is where a user's role holds.
type UserWhere struct {
	Everywhere *bool              `json:"everywhere,omitempty" doc:"Whether the role holds in every place, as it does when this is left out. Without it, it holds for the racks and devices of their teams, and what they see beside those are the places. An admin is one everywhere."`
	Places     []model.PlaceInput `json:"places,omitempty" nullable:"false" maxItems:"200" doc:"Sites and rooms that are given to the user, with what they may do there. With everywhere they add to the role: a viewer who is an operator in one site."`
	TeamIDs    []int64            `json:"team_ids,omitempty" nullable:"false" maxItems:"200" doc:"The teams the user is put into, by their ids. Left out, a user who is there already stays in theirs. Those by a group of the identity provider are the provider's, and stay either way."`
}

// narrow is whether the role does not hold everywhere.
func (w *UserWhere) narrow() bool { return w.Everywhere != nil && !*w.Everywhere }

// UserBody is a user's fields that an admin changes.
type UserBody struct {
	DisplayName string `json:"display_name" maxLength:"100"`
	Role        string `json:"role" enum:"viewer,operator,admin"`
	Disabled    bool   `json:"disabled"`
	UserWhere
}

// user is a user with the places they are given and the teams they are of.
func (s *Server) user(ctx context.Context, q store.Querier, id int64) (*model.User, error) {
	u, err := s.store.GetUser(ctx, q, id)
	if err != nil {
		return nil, err
	}
	one := []model.User{*u}
	err = s.store.FillUsers(ctx, q, sso.SameGroup, one)
	return &one[0], err
}

func (s *Server) registerUsers(api huma.API) {
	huma.Register(api, op("listUsers", http.MethodGet, "/users", admin, "List users", "Users"),
		func(ctx context.Context, _ *struct{}) (*List[model.User], error) {
			us, err := s.store.ListUsers(ctx, s.store.Read())
			if err == nil {
				err = s.store.FillUsers(ctx, s.store.Read(), sso.SameGroup, us)
			}
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return page(us), nil
		})

	users := &resource[UserBody, model.User]{
		entity: "user", noun: "User", path: "/users", tag: "Users",
		get:     s.user,
		name:    func(u *model.User) string { return u.Username },
		version: func(u *model.User) int64 { return u.Version },
		read:    admin,
	}
	users.register(s, api)

	cu := op("createUser", http.MethodPost, "/users", admin, "Add a user", "Users")
	cu.DefaultStatus = http.StatusCreated
	cu.Description += notWithToken
	huma.Register(api, cu, func(ctx context.Context, in *CreateInput[NewUserBody]) (*One[model.User], error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		if err := checkWhere(in.Body.Role, !in.Body.narrow(), in.Body.Places); err != nil {
			return nil, err
		}
		if err := auth.CheckPassword(in.Body.Password); err != nil {
			return nil, fieldProblem("password", "weak", err.Error())
		}
		hash, err := auth.HashPassword(from(ctx), in.Body.Password)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		var out *model.User
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.CreateUser(ctx, tx, &store.NewUser{Username: in.Body.Username, DisplayName: in.Body.DisplayName,
				PasswordHash: hash, Role: in.Body.Role, Locale: in.Body.Locale, Narrow: in.Body.narrow()})
			if err != nil {
				return nil, err
			}
			if err := s.store.SetUserPlaces(ctx, tx, id, in.Body.Places); err != nil {
				return nil, err
			}
			if err := s.store.SetUserTeams(ctx, tx, id, in.Body.TeamIDs); err != nil {
				return nil, err
			}
			if out, err = s.user(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "user", ID: id, Summary: out.Username, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.User]{ETag: etag(out.Version), Body: out}, nil
	})

	uu := op("updateUser", http.MethodPut, "/users/{id}", admin, "Change a user's name, role or whether it is disabled", "Users")
	uu.Description += notWithToken
	huma.Register(api, uu,
		func(ctx context.Context, in *WriteInput[UserBody]) (*One[model.User], error) {
			if err := fromSession(ctx); err != nil {
				return nil, err
			}
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			var out *model.User
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.user(ctx, store.Seen(tx), in.ID)
				if err != nil {
					return nil, err
				}
				// Left out, it stays as it is: a program that was written before there were places sends neither.
				narrow := !before.Everywhere
				if in.Body.Everywhere != nil {
					narrow = in.Body.narrow()
				}
				if in.Body.Role == admin {
					// Who is made an admin has no use for places.
					if err := checkWhere(admin, in.Body.Everywhere == nil || *in.Body.Everywhere, in.Body.Places); err != nil {
						return nil, err
					}
					narrow, in.Body.Places = false, []model.PlaceInput{}
				}
				// The name and the role of a provider's user are what it says at the next sign-in.
				if before.ProviderID != nil && (in.Body.Role != before.Role || in.Body.DisplayName != before.DisplayName || narrow == before.Everywhere) {
					return nil, knownElsewhere()
				}
				// The last admin who can sign in cannot stop being one: nobody could then manage
				// users, and the only way back would be the command line.
				losesAdmin := before.Role == admin && !before.Disabled && before.ProviderID == nil && (in.Body.Role != admin || in.Body.Disabled)
				if losesAdmin {
					if err := s.notLastAdmin(ctx, tx); err != nil {
						return nil, err
					}
				}
				c := &store.UserChange{DisplayName: in.Body.DisplayName, Role: in.Body.Role, Disabled: in.Body.Disabled, Narrow: narrow}
				if err := s.store.UpdateUser(ctx, tx, in.ID, version, c); err != nil {
					return nil, err
				}
				if in.Body.Places != nil {
					if err := s.store.SetUserPlaces(ctx, tx, in.ID, in.Body.Places); err != nil {
						return nil, err
					}
				}
				if in.Body.TeamIDs != nil {
					if err := s.store.SetUserTeams(ctx, tx, in.ID, in.Body.TeamIDs); err != nil {
						return nil, err
					}
				}
				// A disabled user is signed out everywhere at once. Their tokens are refused
				// while they are disabled and work again when they are back.
				if in.Body.Disabled && !before.Disabled {
					if err := s.store.EndSessions(ctx, tx, in.ID, ""); err != nil {
						return nil, err
					}
				}
				if out, err = s.user(ctx, store.Seen(tx), in.ID); err != nil {
					return nil, err
				}
				return &edit{Action: "update", Entity: "user", ID: in.ID, Summary: out.Username, Before: before, After: out}, nil
			})
			if err != nil {
				return nil, err
			}
			return &One[model.User]{ETag: etag(out.Version), Body: out}, nil
		})

	type SetPasswordInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Password string `json:"password" minLength:"1" maxLength:"1024" writeOnly:"true"`
		}
	}
	sp := op("setUserPassword", http.MethodPut, "/users/{id}/password", admin, "Set a user's password", "Users")
	sp.DefaultStatus = http.StatusNoContent
	sp.Description += notWithToken + " Ends the user's sign-ins and revokes their API tokens."
	huma.Register(api, sp, func(ctx context.Context, in *SetPasswordInput) (*Empty, error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		if err := auth.CheckPassword(in.Body.Password); err != nil {
			return nil, fieldProblem("password", "weak", err.Error())
		}
		hash, err := auth.HashPassword(from(ctx), in.Body.Password)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			u, err := s.store.GetUser(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if u.ProviderID != nil {
				return nil, knownElsewhere()
			}
			// Every session of the user ends, the admin's own included when it is their own, and
			// every token of theirs is revoked.
			return &edit{Action: "password", Entity: "user", ID: u.ID, Summary: u.Username}, s.store.SetPassword(ctx, tx, u.ID, hash, "")
		})
		if err == nil {
			s.forgetWrongCodes(in.ID)
		}
		return nil, err
	})

	du := op("deleteUser", http.MethodDelete, "/users/{id}", admin, "Delete a user", "Users")
	du.DefaultStatus = http.StatusNoContent
	du.Description += notWithToken
	huma.Register(api, du, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		if in.ID == principal(ctx).UserID {
			return nil, problem(http.StatusConflict, "self", "You cannot delete yourself; ask another admin.")
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetUser(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if before.Role == admin && !before.Disabled && before.ProviderID == nil {
				if err := s.notLastAdmin(ctx, tx); err != nil {
					return nil, err
				}
			}
			// What they shared with everybody stays, as the views of who deletes them.
			if err := s.store.KeepSharedViews(ctx, tx, principal(ctx).UserID, "id = ?", in.ID); err != nil {
				return nil, err
			}
			// Their tokens and sessions go with them; the audit log keeps their name.
			if err := s.store.DeleteUser(ctx, tx, in.ID, version); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "user", ID: in.ID, Summary: before.Username, Before: before}, nil
		})
		return nil, err
	})
}

// knownElsewhere refuses to change here what an identity provider says of a user.
func knownElsewhere() *Problem {
	return problem(http.StatusConflict, "from_provider", "This user signs in with an identity provider, which has their name, role and password.")
}

// notWithToken is what the description of a change to the users says about tokens.
const notWithToken = " Only from a signed-in page: a token is refused."

// fromSession refuses a change to the users made with a token. Changing a password with a token
// is refused already, and so is making tokens with one; but an admin's token could otherwise
// set its owner's password, sign the owner out and make a new admin, and a leaked token would
// be the account. Users are managed from a signed-in page.
func fromSession(ctx context.Context) error {
	if principal(ctx).Via != "session" {
		return problem(http.StatusForbidden, "forbidden", "Manage users from a signed-in page, not with a token.")
	}
	return nil
}

// notLastAdmin refuses a change that would leave no admin who can sign in.
func (s *Server) notLastAdmin(ctx context.Context, tx *sql.Tx) error {
	n, err := s.store.CountAdmins(ctx, tx)
	if err != nil {
		return err
	}
	if n <= 1 {
		return problem(http.StatusConflict, "last_admin", "This is the last admin who can sign in; make another admin first.")
	}
	return nil
}
