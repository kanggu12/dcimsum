package model

// IdentityProviderFields are what an admin sets of a place people sign in with: an OpenID Connect
// provider or a directory over LDAP. Those of the other kind are empty.
type IdentityProviderFields struct {
	Name    string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"On the button of the sign-in page, for oidc."`
	Kind    string `db:"kind" json:"kind" enum:"oidc,ldap" doc:"oidc is OpenID Connect, as Keycloak, Entra ID, Okta and Google speak it; ldap a directory, as Active Directory, OpenLDAP and FreeIPA. It cannot be changed later."`
	Enabled bool   `db:"enabled" json:"enabled"`

	AdminGroups    Tags   `db:"admin_groups" json:"admin_groups,omitempty" maxItems:"50" nullable:"false" doc:"The groups whose members are admins; the highest role of a person's groups counts."`
	OperatorGroups Tags   `db:"operator_groups" json:"operator_groups,omitempty" maxItems:"50" nullable:"false"`
	ViewerGroups   Tags   `db:"viewer_groups" json:"viewer_groups,omitempty" maxItems:"50" nullable:"false"`
	DefaultRole    string `db:"default_role" json:"default_role,omitempty" enum:"none,viewer,operator" default:"none" doc:"The role of people in none of the groups; none does not let them in."`
	CA             string `db:"ca" json:"ca,omitempty" maxLength:"65536" doc:"Certificates in PEM to trust for the provider beside the system's, for a certificate authority of one's own; for ldap also a server's own certificate."`

	Issuer        string `db:"issuer" json:"issuer,omitempty" maxLength:"1024" doc:"oidc: the issuer's address, as https://sso.example.com/realms/main; what is under /.well-known/openid-configuration there says the rest."`
	ClientID      string `db:"client_id" json:"client_id,omitempty" maxLength:"255" doc:"oidc: what dcimsum is registered as."`
	Scopes        string `db:"scopes" json:"scopes,omitempty" maxLength:"500" doc:"oidc: the scopes asked for, with spaces between; empty is openid profile email."`
	UsernameClaim string `db:"username_claim" json:"username_claim,omitempty" maxLength:"100" doc:"oidc: the claim with the user name; empty is preferred_username."`
	GroupsClaim   string `db:"groups_claim" json:"groups_claim,omitempty" maxLength:"100" doc:"oidc: the claim with the groups; empty is groups. Dots lead into it, as realm_access.roles."`

	Servers      Tags   `db:"servers" json:"servers,omitempty" maxItems:"5" nullable:"false" doc:"ldap: the servers as host or host:port, asked in this order until one answers."`
	Security     string `db:"security" json:"security,omitempty" enum:"tls,starttls,none" default:"tls" doc:"ldap: tls starts with it (636), starttls turns to it after connecting (389), none sends passwords as they are."`
	BindDN       string `db:"bind_dn" json:"bind_dn,omitempty" maxLength:"1024" doc:"ldap: the account that looks people up; empty looks them up as nobody."`
	BaseDN       string `db:"base_dn" json:"base_dn,omitempty" maxLength:"1024" doc:"ldap: where the people are, as dc=example,dc=com."`
	UserFilter   string `db:"user_filter" json:"user_filter,omitempty" maxLength:"1024" doc:"ldap: finds a person, with {username} for what was typed; empty finds people by username_attr."`
	UsernameAttr string `db:"username_attr" json:"username_attr,omitempty" maxLength:"100" doc:"ldap: the attribute with the user name; empty is uid. Active Directory has sAMAccountName."`
	GroupBaseDN  string `db:"group_base_dn" json:"group_base_dn,omitempty" maxLength:"1024" doc:"ldap: where the groups are, for a directory whose people have no memberOf, or for groups in groups."`
	GroupFilter  string `db:"group_filter" json:"group_filter,omitempty" maxLength:"1024" doc:"ldap: finds the groups of a person, with {dn} and {username}; empty is (member={dn})."`
}

// IdentityProviderInput is a provider as it is sent in. The secret goes in and never comes out.
type IdentityProviderInput struct {
	IdentityProviderFields
	Secret *string `db:"-" json:"secret,omitempty" maxLength:"4096" writeOnly:"true" doc:"The client secret, or the password of bind_dn. Left out of a change, the stored one stays; empty takes it away."`
}

// IdentityProvider is a stored provider, without its secret.
type IdentityProvider struct {
	Meta
	IdentityProviderFields
	HasSecret bool `db:"has_secret" json:"has_secret"`
	// Users is how many have signed in with it; they go when it is deleted.
	Users int64 `db:"-" json:"users" doc:"How many users sign in with it. They are deleted with it."`
}
