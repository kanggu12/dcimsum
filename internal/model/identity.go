package model

// IdentityProviderFields are what an admin sets of a place people sign in with: an OpenID Connect
// provider, a SAML 2.0 one or a directory over LDAP. Those of the other kinds are empty.
type IdentityProviderFields struct {
	Name    string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"On the button of the sign-in page, for oidc and saml."`
	Kind    string `db:"kind" json:"kind" enum:"oidc,saml,ldap" doc:"oidc is OpenID Connect, as Keycloak, Entra ID, Okta and Google speak it; saml is SAML 2.0, as those, AD FS, Shibboleth and SimpleSAMLphp speak it; ldap a directory, as Active Directory, OpenLDAP and FreeIPA. It cannot be changed later."`
	Enabled bool   `db:"enabled" json:"enabled"`

	AdminGroups    Tags   `db:"admin_groups" json:"admin_groups,omitempty" maxItems:"50" nullable:"false" doc:"The groups whose members are admins; the highest role of a person's groups counts."`
	OperatorGroups Tags   `db:"operator_groups" json:"operator_groups,omitempty" maxItems:"50" nullable:"false"`
	ViewerGroups   Tags   `db:"viewer_groups" json:"viewer_groups,omitempty" maxItems:"50" nullable:"false"`
	DefaultRole    string `db:"default_role" json:"default_role,omitempty" enum:"none,viewer,operator" default:"none" doc:"The role of people in none of the groups; none does not let them in."`
	// PlaceGroups are the groups that are given some places and not everything (teams.go).
	PlaceGroups []PlaceGroup `db:"-" json:"place_groups,omitempty" maxItems:"50" nullable:"false" doc:"Groups whose people see some sites and rooms and not everything. They count for people in none of the groups of a role above."`
	CA          string       `db:"ca" json:"ca,omitempty" maxLength:"65536" doc:"Certificates in PEM to trust for the provider beside the system's, for a certificate authority of one's own; for ldap also a server's own certificate."`

	Issuer        string `db:"issuer" json:"issuer,omitempty" maxLength:"1024" doc:"oidc: the issuer's address, as https://sso.example.com/realms/main; what is under /.well-known/openid-configuration there says the rest. saml: the provider's entity ID, as its metadata has it."`
	ClientID      string `db:"client_id" json:"client_id,omitempty" maxLength:"255" doc:"oidc: what dcimsum is registered as."`
	Scopes        string `db:"scopes" json:"scopes,omitempty" maxLength:"500" doc:"oidc: the scopes asked for, with spaces between; empty is openid profile email."`
	UsernameClaim string `db:"username_claim" json:"username_claim,omitempty" maxLength:"255" doc:"oidc: the claim with the user name; empty is preferred_username. saml: the attribute with it, or NameID; empty is what saml.names says."`
	GroupsClaim   string `db:"groups_claim" json:"groups_claim,omitempty" maxLength:"255" doc:"oidc: the claim with the groups; empty is groups. Dots lead into it, as realm_access.roles. saml: the attribute with them; empty is what saml.names says."`

	MetadataURL      string `db:"metadata_url" json:"metadata_url,omitempty" maxLength:"2048" doc:"saml: where the provider's metadata is. Over https it is read again once a day, and when an answer is signed with a certificate that is not known yet."`
	SignInURL        string `db:"sign_in_url" json:"sign_in_url,omitempty" maxLength:"2048" doc:"saml: where people are sent to sign in, the address of the HTTP-Redirect binding in the metadata."`
	Certificates     string `db:"certificates" json:"certificates,omitempty" maxLength:"65536" doc:"saml: the certificates in PEM that the provider signs with. An answer signed with any other is refused."`
	NameClaim        string `db:"name_claim" json:"name_claim,omitempty" maxLength:"255" doc:"saml: the attribute with the person's name for people; empty is what saml.names says."`
	EmailClaim       string `db:"email_claim" json:"email_claim,omitempty" maxLength:"255" doc:"saml: the attribute with the mail address, which is the user name of people without another; empty is what saml.names says."`
	AllowUnsolicited bool   `db:"allow_unsolicited" json:"allow_unsolicited,omitempty" doc:"saml: whether people can begin at the provider, from its page of applications. Such an answer is taken from any browser that brings it."`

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
	// MetadataAt and MetadataError are how the last reading of a SAML provider's metadata went.
	MetadataAt    *Millis `db:"metadata_at" json:"metadata_at,omitempty" doc:"saml: when the metadata was last read from metadata_url, or was tried to."`
	MetadataError string  `db:"metadata_error" json:"metadata_error,omitempty" doc:"saml: why the last reading failed; empty when it did not. What was read before is used on."`
	// Users is how many have signed in with it; they go when it is deleted.
	Users int64      `db:"-" json:"users" doc:"How many users sign in with it. They are deleted with it."`
	SAML  *SAMLAbout `db:"-" json:"saml,omitempty" doc:"What the settings of a SAML provider come to."`
}

// SAMLAbout is what the settings of a SAML provider come to, worked out when it is read.
type SAMLAbout struct {
	Maker        string            `json:"maker" enum:",keycloak,entra,okta,adfs,shibboleth,simplesamlphp" doc:"Which product the entity ID and the sign-in address are of; empty when they do not show it."`
	Certificates []SAMLCertificate `json:"certificates" nullable:"false"`
	Names        SAMLNames         `json:"names" doc:"The attributes that are looked for first where the provider's own fields are empty."`
}

// SAMLCertificate is a certificate a provider signs with, for people to compare and to see its end.
type SAMLCertificate struct {
	Subject   string `json:"subject"`
	SHA256    string `json:"sha256" doc:"The fingerprint, in hex with colons between."`
	NotBefore Millis `json:"not_before"`
	NotAfter  Millis `json:"not_after" doc:"The end: after it nothing signed with this certificate is taken."`
}

// SAMLNames are the attributes of an assertion that say who someone is.
type SAMLNames struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Groups   string `json:"groups"`
}

// SAMLAttribute is one attribute as an assertion brought it.
type SAMLAttribute struct {
	Name     string   `json:"name"`
	Friendly string   `json:"friendly_name,omitempty"`
	Values   []string `json:"values" nullable:"false"`
}
