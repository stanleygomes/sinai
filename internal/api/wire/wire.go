// Package wire holds the messages between the interfaces and the service:
// JSON over HTTP on a Unix socket.
package wire

import (
	"encoding/json"
	"io"
	"time"

	"github.com/stanleygomes/sinai/internal/domain"
)

// Paths of the agent socket.
const (
	PathConnections = "/v1/connections"
	PathTables      = "/v1/tables"
	PathDescribe    = "/v1/describe"
	PathQuery       = "/v1/query"
	PathExecute     = "/v1/execute"
	PathExport      = "/v1/export"
	PathRequests    = "/v1/requests"
	PathRequest     = "/v1/request"
)

// Paths of the admin socket.
const (
	PathAdminConnections = "/admin/connections"
	PathAdminSave        = "/admin/connections/save"
	PathAdminRemove      = "/admin/connections/remove"
	PathAdminTest        = "/admin/connections/test"
	PathAdminSSHKey      = "/admin/ssh/key"
	PathAdminSSHSave     = "/admin/ssh/save"
	PathAdminSSHRemove   = "/admin/ssh/remove"
	PathAdminAllow       = "/admin/allow"
	PathAdminRevoke      = "/admin/revoke"
	PathAdminPending     = "/admin/pending"
	PathAdminRequest     = "/admin/request"
	PathAdminApprove     = "/admin/approve"
	PathAdminReject      = "/admin/reject"
	PathAdminLog         = "/admin/log"
)

// HeaderVia says which interface calls: cli or mcp.
const HeaderVia = "Sinai-Via"

// Empty is a message with nothing to say.
type Empty struct{}

// Failure is the body of an answer that is not 200.
type Failure struct {
	Code    domain.Code `json:"code"`
	Message string      `json:"message"`
}

// Connection is a connection as its user sees it: no host, no login.
type Connection struct {
	Name        string `json:"name" jsonschema:"name to use in the other calls"`
	Engine      string `json:"engine" jsonschema:"database engine, which decides the language of the statements"`
	Database    string `json:"database,omitempty" jsonschema:"database it opens"`
	Environment string `json:"environment" jsonschema:"production, test or development"`
	Access      string `json:"access" jsonschema:"read: only reads; approval: changes wait for a person; write: row changes run at once"`
	Example     string `json:"example,omitempty" jsonschema:"a statement in the language of this engine"`
}

// Connections is the list of them.
type Connections struct {
	Connections []Connection `json:"connections" jsonschema:"databases you can use"`
}

// About points to a connection, and maybe to a table in it.
type About struct {
	Connection string `json:"connection"`
	Table      string `json:"table,omitempty"`
}

// Tables is the list of tables.
type Tables struct {
	Tables []domain.Object `json:"tables" jsonschema:"tables, views, collections or keys"`
}

// Statement is something to run.
type Statement struct {
	Connection string `json:"connection"`
	Statement  string `json:"statement,omitempty"`
	Table      string `json:"table,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

// Rows is a result, with each cell as the service wrote it.
type Rows struct {
	Columns   []domain.Column     `json:"columns"`
	Rows      [][]json.RawMessage `json:"rows"`
	Truncated bool                `json:"truncated"`
}

// Result is what one statement gave.
type Result struct {
	Rows     *Rows  `json:"result,omitempty"`
	Affected *int64 `json:"affected,omitempty"`
}

// Execution is what came of a change.
type Execution struct {
	Results []Result `json:"results,omitempty"`
	Request *Request `json:"request,omitempty"`
}

// ID points to a request.
type ID struct {
	ID int `json:"id"`
	// Statement, when approving, is the text the person read.
	Statement string `json:"statement,omitempty"`
}

// Request is a change that waits for a person, or its end.
type Request struct {
	ID          int       `json:"id"`
	User        string    `json:"user"`
	Program     string    `json:"program,omitempty"`
	Via         string    `json:"via,omitempty"`
	Connection  string    `json:"connection"`
	Environment string    `json:"environment"`
	Statement   string    `json:"statement"`
	Class       string    `json:"class"`
	Reason      string    `json:"reason,omitempty"`
	Status      string    `json:"status"`
	Created     time.Time `json:"created"`
	Expires     time.Time `json:"expires"`
	DecidedBy   string    `json:"decided_by,omitempty"`
	Results     []Result  `json:"results,omitempty"`
	Error       string    `json:"error,omitempty"`
}

// Requests is the list of them.
type Requests struct {
	Requests []Request `json:"requests"`
}

// Line is one line of an export: columns first, then rows, then the end.
type Line struct {
	Columns []domain.Column   `json:"columns,omitempty"`
	Row     []json.RawMessage `json:"row,omitempty"`
	End     bool              `json:"end,omitempty"`
	Failure *Failure          `json:"failure,omitempty"`
}

// Save creates or changes a connection. Only here a password travels, from
// the keyboard of the administrator to the vault.
type Save struct {
	Name          string            `json:"name"`
	New           bool              `json:"new"`
	Fields        map[string]string `json:"fields"`
	Password      *string           `json:"password,omitempty"`
	WritePassword *string           `json:"write_password,omitempty"`
}

// Saved is the answer to [Save].
type Saved struct {
	Connection    domain.Connection `json:"connection"`
	NeedsPassword bool              `json:"needs_password"`
	Exposed       bool              `json:"exposed"`
}

// Tested is how a login went.
type Tested struct {
	CanWrite bool `json:"can_write"`
}

// Everything is the whole catalog.
type Everything struct {
	Connections []domain.Connection `json:"connections"`
	SSH         []domain.SSHProfile `json:"ssh"`
	Grants      []domain.Grant      `json:"grants"`
}

// SSHKey asks for, or gives, the key of an SSH server.
type SSHKey struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Key         string `json:"key,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// SSHSave creates or replaces an SSH profile.
type SSHSave struct {
	Profile    domain.SSHProfile `json:"profile"`
	Secret     string            `json:"secret"`
	Passphrase string            `json:"passphrase,omitempty"`
}

// Grant gives or takes a permission.
type Grant struct {
	User       string `json:"user"`
	Connection string `json:"connection"`
	Level      string `json:"level,omitempty"`
}

// Write puts v on w as one line of JSON, with <, > and & as they are.
func Write(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(v)
}
