package model

// The two ways an openDCIM is signed in to.
const (
	// OpenDCIMKey sends the user and the API key that openDCIM gives each user, as openDCIM asks when
	// it signs people in itself.
	OpenDCIMKey = "key"
	// OpenDCIMBasic sends the user name and password to the web server in front of openDCIM, as with
	// openDCIM's default.
	OpenDCIMBasic = "basic"
)

// OpenDCIMFields is what an openDCIM that things are taken in from is besides its key or password.
type OpenDCIMFields struct {
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	URL         string `db:"url" json:"url" minLength:"1" maxLength:"2000" doc:"The openDCIM's address, as its pages open: https://dcim.example.net or https://dcim.example.net/opendcim."`
	Auth        string `db:"auth" json:"auth,omitempty" enum:"key,basic" default:"basic" doc:"key sends the user and the API key that openDCIM shows on the user's page, for an openDCIM that signs people in itself (LDAP, AD, SAML or OIDC). basic sends the user name and password to the web server in front of it, for an openDCIM that leaves signing in to the web server, which is its default."`
	User        string `db:"username" json:"user" minLength:"1" maxLength:"255" doc:"The openDCIM user, who needs global read access."`
	CA          string `db:"ca" json:"ca,omitempty" maxLength:"200000" doc:"The certificate of the authority that signed the address's certificate, or that certificate itself, in PEM. Empty trusts the authorities this server's system trusts."`
	InsecureTLS bool   `db:"insecure_tls" json:"insecure_tls,omitempty" doc:"Read an openDCIM whose TLS certificate cannot be verified, such as a self-signed one."`
	Weights     string `db:"weights" json:"weights,omitempty" enum:"lb,kg" default:"lb" doc:"The unit openDCIM's weights are in, as its configuration sets it: its API does not say."`
	Attributes  Tags   `db:"attributes" json:"attributes,omitempty" maxItems:"60" nullable:"false" doc:"The custom attributes to read of its devices, by their labels as openDCIM has them. Its API does not say which there are. Each goes into the custom field here (/fields) of that name or key, or into a new one of text."`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// OpenDCIMInput is an openDCIM as it is sent in. The key or password goes in and never comes back out.
type OpenDCIMInput struct {
	OpenDCIMFields
	Secret *string `db:"-" json:"secret,omitempty" maxLength:"1000" writeOnly:"true" doc:"The user's API key with auth key, the password with basic. Left out of a change, the stored one stays."`
}

// OpenDCIM is an openDCIM that things are taken in from.
type OpenDCIM struct {
	Meta
	OpenDCIMFields
	HasSecret  bool    `db:"has_secret" json:"has_secret"`
	ImportedAt *Millis `db:"imported_at" json:"imported_at" doc:"When what it had was last taken in; null before the first time."`
}
