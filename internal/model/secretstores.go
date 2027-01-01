package model

import "strings"

// SecretStoreFields is what a secret store is besides what signs in to it.
type SecretStoreFields struct {
	Name string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	URL  string `db:"url" json:"url" minLength:"1" maxLength:"2000" doc:"The address of a HashiCorp Vault or an OpenBao, such as https://vault.example.com:8200."`
	CA   string `db:"ca" json:"ca,omitempty" maxLength:"200000" doc:"The certificate of the authority that signed the address's certificate, in PEM. Empty trusts the authorities this server's machine does."`
	// Namespace is of Vault Enterprise and OpenBao.
	Namespace string `db:"namespace" json:"namespace,omitempty" maxLength:"500" doc:"The namespace that everything is in; empty for the root."`
	Auth      string `db:"auth" json:"auth" enum:"token,approle" doc:"How dcimsum signs in: with a token, which it renews where that is allowed, or with an AppRole."`
	AuthMount string `db:"auth_mount" json:"auth_mount,omitempty" maxLength:"200" doc:"For approle: where the method is mounted; empty is approle."`
	RoleID    string `db:"role_id" json:"role_id,omitempty" maxLength:"500" doc:"For approle: the role's id. Its secret id is the secret."`

	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// SameDoor is whether what signs in to a store does so with other settings too. It goes only where it was
// meant for, as an admin who was never told it could otherwise have it sent to a server of their own.
func (a *SecretStoreFields) SameDoor(b *SecretStoreFields) bool {
	return a.URL == b.URL && strings.TrimSpace(a.CA) == strings.TrimSpace(b.CA) && a.Namespace == b.Namespace && a.Auth == b.Auth && a.AuthMount == b.AuthMount && a.RoleID == b.RoleID
}

// SecretStoreInput is a store as it is sent in.
type SecretStoreInput struct {
	SecretStoreFields
	Secret *string `db:"-" json:"secret,omitempty" maxLength:"20000" writeOnly:"true" doc:"The token, or the secret id of the AppRole. Left out of a change, the stored one stays."`
}

// SecretStore is a stored one, without what signs in to it.
type SecretStore struct {
	Meta
	SecretStoreFields
	HasSecret bool `db:"has_secret" json:"has_secret"`
	// How the last reading went, of whichever credential.
	AskedAt    *Millis `db:"asked_at" json:"asked_at" doc:"When it was last asked for a secret."`
	AnsweredAt *Millis `db:"answered_at" json:"answered_at" doc:"When it last gave all that it was asked for."`
	Error      string  `db:"error" json:"error" doc:"Why the last reading failed, as collection names it: unreachable, timeout, auth, permission, certificate, protocol, not_configured. Empty when it did not."`
	Detail     string  `db:"detail" json:"detail"`
	// UsedBy counts the credentials that are in it, and the Refs.
	UsedBy int64 `db:"-" json:"used_by" doc:"How many credentials and others have their secret in it."`
	// Refs are filled in where the secrets can be opened.
	Refs []SecretRef `db:"-" json:"refs" nullable:"false" doc:"What else has its secret in it, besides the credentials: clusters, NetBoxes, openDCIMs, identity providers and alert channels whose secret was sent as store://NAME/PATH#FIELD."`
}

// SecretRef is something besides a credential whose secret is in a store.
type SecretRef struct {
	Entity string `json:"entity" enum:"cluster,netbox,opendcim,identity_provider,alert_channel"`
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Part   string `json:"part,omitempty" enum:"address,secret" doc:"Of an alert channel: whether it is the webhook's address or the secret."`
	Path   string `json:"path"`
	Field  string `json:"field"`
}

// SecretPlace is where a credential's secret is, when that is not here.
type SecretPlace struct {
	StoreID         *int64 `db:"store_id" json:"store_id,omitempty" minimum:"1" doc:"The secret store that has it. Left out, the secret is kept here, sealed."`
	Path            string `db:"store_path" json:"store_path,omitempty" maxLength:"1000" doc:"With store_id: the secret in it with its mount in front, as secret/dc/bmc."`
	Field           string `db:"store_field" json:"store_field,omitempty" maxLength:"200" doc:"With store_id: the field that is the password, the private key or the community."`
	PassphraseField string `db:"store_passphrase_field" json:"store_passphrase_field,omitempty" maxLength:"200" doc:"With store_id: the field that opens the private key, or that has the privacy password of SNMP version 3."`
}
