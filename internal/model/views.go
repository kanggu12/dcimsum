package model

// ViewPages are the pages whose filters can be kept under a name: the lists that have their search,
// their filters and their order in the address.
var ViewPages = []string{"devices", "racks", "issues", "audit"}

// SavedViewInput is a list's filters, its search and its order under a name.
type SavedViewInput struct {
	Page string `db:"page" json:"page" enum:"devices,racks,issues,audit" doc:"The list it is of."`
	Name string `db:"name" json:"name" minLength:"1" maxLength:"80"`
	// Query is checked and put in order where it is stored.
	Query  string `db:"query" json:"query" minLength:"1" maxLength:"2000" doc:"What stands after the ? in the address of the page, such as kind=server&health=critical. It is kept with its keys in order and without the page number."`
	Shared bool   `db:"shared" json:"shared" required:"false" doc:"Whether everybody has it in the list. Sharing takes an operator."`
}

// SavedView is a stored view.
type SavedView struct {
	Meta
	SavedViewInput
	UserID int64 `db:"user_id" json:"user_id" doc:"Who saved it. They and, when it is shared, admins can change it."`
	// Owner is the name of who saved it, for the others it is shared with.
	Owner string `db:"-" json:"owner"`
}
