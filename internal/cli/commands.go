package cli

// Commands lists every command, in the order of the help.
func Commands() []Command {
	return append(everyone(), administrator()...)
}

func everyone() []Command {
	return []Command{
		{
			Path: []string{"connections"}, Summary: "List the databases you can use", run: connections, Flags: []Flag{formatFlag},
			Details: []string{"Only the ones you have permission for. ACCESS tells what you can do: read only reads; approval also proposes changes, which wait for a person; write changes rows at once, except in production, and what is hard to undo still waits."},
			Examples: [][2]string{
				{"sinai connections", "What can I use?"},
				{"sinai connections --format json", "The same, for a program"},
			},
		},
		{
			Path: []string{"tables"}, Args: "CONNECTION", Min: 1, Max: 1, Summary: "List tables, views, collections or keys", run: tables, Flags: []Flag{formatFlag},
			Details:  []string{"Of Redis, 1000 keys at most: look for others with SCAN 0 MATCH pattern, in query."},
			Examples: [][2]string{{"sinai tables shop", "Everything with rows in the connection shop"}},
		},
		{
			Path: []string{"describe"}, Args: "CONNECTION TABLE", Min: 2, Max: 2, Summary: "Show how a table is made", run: describe, Flags: []Flag{formatFlag},
			Details:  []string{"Columns, primary key, indexes and foreign keys, and the CREATE statement when the server writes one. Of a MongoDB collection, the fields seen in the first 100 documents."},
			Examples: [][2]string{{"sinai describe shop customers", "The table customers"}, {"sinai describe shop sales.orders", "A table of another schema"}},
		},
		{
			Path: []string{"query"}, Args: "CONNECTION STATEMENT", Min: 2, Max: 2, Summary: "Read data, without changing anything", run: query,
			Flags: []Flag{formatFlag, {Name: "limit", Value: "ROWS", Help: "How many rows to bring: 100 by default, 1000 at most. For more, use export."}},
			Details: []string{
				"One statement, in the language of the engine: SQL, the Mongo shell (db.customers.find({})) or redis-cli (GET key). With - as the statement, it comes from standard input.",
				"What is not a read is refused before it reaches the database, and the read runs in a transaction that cannot write, where the database has one.",
			},
			Examples: [][2]string{
				{`sinai query shop "select name, city from customers limit 5"`, "Five customers"},
				{`sinai query shop - < report.sql`, "A statement from a file"},
				{`sinai query events "db.clicks.find({page: 'home'}).limit(3)"`, "In MongoDB"},
			},
		},
		{
			Path: []string{"execute"}, Args: "CONNECTION STATEMENT", Min: 2, Max: 2, Summary: "Change data, or ask to", run: execute,
			Flags: []Flag{formatFlag, {Name: "wait", Help: "When the change needs approval, wait for the answer instead of leaving with code 5."}},
			Details: []string{
				"Whether it runs now, waits for a person or is denied depends on the permission, and no option changes that. A change that waits gets a number and leaves with code 5; nothing ran. It expires in 15 minutes.",
				"Several statements separated by ; run in one transaction: all of them stay, or none does. Redis takes one command per line and does not undo: if one fails while it runs, the others stay, and the error says so.",
				"If the connection is lost while the change is being saved, the error says that it may have been saved: look at the data before you send it again.",
			},
			Examples: [][2]string{
				{`sinai execute shop "update customers set city = 'Lisbon' where id = 7"`, "Change a row"},
				{`sinai execute shop "drop table old_orders" --wait`, "Ask, and wait for the person"},
			},
		},
		{
			Path: []string{"export"}, Args: "CONNECTION TABLE", Min: 1, Max: 2, Summary: "Save a whole table or query to a file", run: export,
			Flags: []Flag{
				{Name: "out", Value: "FILE", Help: "The file to create. Without it, the rows go to standard output. An existing file is not replaced."},
				{Name: "query", Value: "STATEMENT", Help: "Export the result of a read instead of a table."},
				{Name: "format", Value: "csv|json", Help: "csv is the default; json writes one object per row."},
			},
			Examples: [][2]string{
				{"sinai export shop customers --out customers.csv", "A whole table"},
				{`sinai export shop --query "select * from orders where total > 100" --format json --out big.json`, "The result of a query"},
			},
		},
		{
			Path: []string{"requests"}, Summary: "List the changes you asked for", run: requests, Flags: []Flag{formatFlag},
			Examples: [][2]string{{"sinai requests", "What waits, what ran and what was refused"}},
		},
		{
			Path: []string{"request"}, Args: "NUMBER", Min: 1, Max: 1, Summary: "Show one of your requests and its result", run: request,
			Flags:    []Flag{formatFlag, {Name: "wait", Help: "Wait for the answer, if it still waits."}},
			Examples: [][2]string{{"sinai request 42 --wait", "Wait for the answer to request 42"}},
		},
		{
			Path: []string{"mcp"}, Summary: "Serve an agent over the Model Context Protocol", run: serveMCP,
			Details:  []string{"It speaks on standard input and output, so the agent starts it. It has the same rules as this command line. The tools are in docs/MCP.md."},
			Examples: [][2]string{{"claude mcp add --scope user sinai -- sinai mcp", "Add it to Claude Code"}, {"codex mcp add sinai -- sinai mcp", "Add it to Codex"}},
		},
		{
			Path: []string{"doctor"}, Summary: "Check whether this machine keeps the agent out", run: doctor,
			Details:  []string{"It looks for what would let an agent go around Sinai: a user that is root in practice (docker, lxd, sudo without a password), files open to others, another sinai earlier in the PATH."},
			Examples: [][2]string{{"sinai doctor", "Run it as the user that runs the agent"}},
		},
		{
			Path: []string{"completion"}, Args: "bash|zsh", Min: 1, Max: 1, Summary: "Print the completion for a shell", run: completion,
			Examples: [][2]string{{"source <(sinai completion bash)", "Turn it on in this shell"}},
		},
		{
			Path: []string{"help"}, Args: "[COMMAND]", Max: 2, Summary: "Explain a command", run: help,
			Examples: [][2]string{{"sinai help query", "How to query"}, {"sinai help exit-codes", "What the exit codes mean"}},
		},
		{
			Path: []string{"version"}, Summary: "Print the version", run: version,
			Examples: [][2]string{{"sinai version", "Which version is this?"}},
		},
	}
}

var fields = []Flag{
	{Name: "url", Value: "URL", Help: "Engine, user, host, port and database at once: postgres://app@db.example.com/shop. Without the password."},
	{Name: "engine", Value: "NAME", Help: "postgres, mysql, mariadb, sqlserver, oracle, sqlite, mongodb or redis."},
	{Name: "host", Value: "HOST", Help: "The server. The default is localhost."},
	{Name: "port", Value: "PORT", Help: "The default is the usual one of the engine."},
	{Name: "database", Value: "NAME", Help: "Database; service name on Oracle, number on Redis, absolute path of the file on SQLite."},
	{Name: "user", Value: "USER", Help: "The database user for reads. The best one is a user that can only read."},
	{Name: "write-user", Value: "USER", Help: "Another database user, only for changes that were allowed. Without it, --user is used for both."},
	{Name: "env", Value: "ENVIRONMENT", Help: "production, test or development. The default is production, the strictest."},
	{Name: "tls", Value: "verify|off", Help: "verify checks the certificate of the server. off is only accepted on this machine or through SSH."},
	{Name: "ca", Value: "FILE", Help: "PEM file with the authority that signed the certificate, when it is not a public one."},
	{Name: "ssh", Value: "PROFILE", Help: "Go through this SSH profile (see: sinai ssh add)."},
	{Name: "option", Value: "NAME=VALUE", Help: "Particular to an engine: sid (Oracle), auth_source and replica_set (MongoDB). It can be repeated."},
	{Name: "password-stdin", Help: "Read the password from standard input instead of asking. With --write-user, its password is the second line."},
}

func administrator() []Command {
	password := Flag{Name: "password", Help: "Type the password again."}
	return []Command{
		{
			Path: []string{"connections", "add"}, Args: "NAME", Min: 1, Max: 1, Admin: true, Summary: "Register a database", run: add, Flags: fields,
			Details: []string{
				"The password is asked for, without showing it, and goes straight to the vault of the service. Nothing shows it again. There is no option to give it in the command line, because other programs can read command lines.",
				"Nobody can use the new connection until sinai allow. It is tested at the end, and Sinai warns when the user for reads could also write.",
			},
			Examples: [][2]string{
				{"sudo sinai connections add shop --url postgres://reader@db.example.com/shop --env production", "PostgreSQL in production"},
				{"sudo sinai connections add shop-test --url mysql://reader@localhost/shop --write-user app --env test", "With another user for changes"},
				{"sudo sinai connections add notes --engine sqlite --database /srv/notes.db --env development", "A SQLite file"},
			},
		},
		{
			Path: []string{"connections", "edit"}, Args: "NAME", Min: 1, Max: 1, Admin: true, Summary: "Change a connection", run: edit, Flags: append([]Flag{password}, fields...),
			Details:  []string{"Only what is given changes. When the server changes (host, port, TLS or SSH), the saved password no longer serves and is asked for again: that keeps it from being sent to a fake server. Requests that wait are cancelled."},
			Examples: [][2]string{{"sudo sinai connections edit shop --password", "Change the password"}, {"sudo sinai connections edit shop --host db2.example.com", "The server moved"}},
		},
		{
			Path: []string{"connections", "rm"}, Args: "NAME", Min: 1, Max: 1, Admin: true, Summary: "Delete a connection", run: remove,
			Details:  []string{"Its permissions and passwords go with it. The history stays."},
			Examples: [][2]string{{"sudo sinai connections rm shop", "Forget shop"}},
		},
		{
			Path: []string{"connections", "test"}, Args: "NAME", Min: 1, Max: 1, Admin: true, Summary: "Log in and check a connection", run: test,
			Examples: [][2]string{{"sudo sinai connections test shop", "Does it answer? Can its reader write?"}},
		},
		{
			Path: []string{"connections", "import"}, Args: "FILE", Min: 1, Max: 1, Admin: true, Summary: "Bring the connections of the old Sinai", run: importOld,
			Details:  []string{"It reads the connections.toml of the desktop version. Passwords do not come: type each one with sinai connections edit NAME --password. What already exists is left alone."},
			Examples: [][2]string{{"sudo sinai connections import ~/.config/sinai/connections.toml", "From the usual place"}},
		},
		{
			Path: []string{"allow"}, Args: "USER CONNECTION LEVEL", Min: 3, Max: 3, Admin: true, Summary: "Let a user use a connection", run: allow,
			Details: []string{
				"USER is a user of this machine: the one that runs the agent. LEVEL is read, approval or write.",
				"read: only reads. approval: reads, and every change waits for sinai approve. write: rows change at once; CREATE, ALTER, DROP, TRUNCATE and changes without WHERE still wait. Production does not take write.",
			},
			Examples: [][2]string{{"sudo sinai allow ana shop read", "Ana, and her agents, can read"}, {"sudo sinai allow ana shop-test write", "And change the test one"}},
		},
		{
			Path: []string{"revoke"}, Args: "USER CONNECTION", Min: 2, Max: 2, Admin: true, Summary: "Take a permission away", run: revoke,
			Examples: [][2]string{{"sudo sinai revoke ana shop", "Ana no longer sees shop"}},
		},
		{
			Path: []string{"grants"}, Admin: true, Summary: "List every connection and who can use it", run: grants, Flags: []Flag{formatFlag},
			Examples: [][2]string{{"sudo sinai grants", "Who can do what?"}},
		},
		{
			Path: []string{"pending"}, Admin: true, Summary: "List the changes that wait for you", run: pending, Flags: []Flag{formatFlag},
			Examples: [][2]string{{"sudo sinai pending", "What are the agents asking for?"}},
		},
		{
			Path: []string{"approve"}, Args: "[NUMBER]", Max: 1, Admin: true, Summary: "Read a change, and run it", run: approve,
			Details:  []string{"It shows who asked, where, and the whole statement, and runs it only after you type yes. It runs once, exactly as shown.", "Without a number, it goes through everything that waits: yes runs, no refuses, Enter leaves it for later."},
			Examples: [][2]string{{"sudo sinai approve", "Decide everything that waits"}, {"sudo sinai approve 42", "Look at request 42 and decide"}},
		},
		{
			Path: []string{"reject"}, Args: "NUMBER", Min: 1, Max: 1, Admin: true, Summary: "Refuse a change", run: reject,
			Examples: [][2]string{{"sudo sinai reject 42", "Say no to request 42"}},
		},
		{
			Path: []string{"log"}, Admin: true, Summary: "Read the history of everything that was asked", run: history,
			Details: []string{"Every call is there, from the command line and from MCP, also the denied ones: who, when, from which program, the connection, the whole statement and how it ended. A change is written before it runs. Nothing deletes a line; the files are in /var/log/sinai, one per month."},
			Flags: []Flag{
				{Name: "since", Value: "TIME", Help: "30m, 2h, 7d or a date."},
				{Name: "connection", Value: "NAME", Help: "Only this connection."},
				{Name: "user", Value: "USER", Help: "Only this user."},
				{Name: "via", Value: "cli|mcp", Help: "Only what came from one interface."},
				{Name: "outcome", Value: "OUTCOME", Help: "started, done, pending, denied or failed."},
				{Name: "search", Value: "TEXT", Help: "Only with this text in the statement, the detail or the error."},
				{Name: "request", Value: "NUMBER", Help: "The story of one request."},
				{Name: "limit", Value: "N", Help: "The last N events. The default is 50; 0 brings all."},
				{Name: "full", Help: "Show whole statements, one event after another."},
				{Name: "follow", Help: "Keep printing what happens."},
				{Name: "format", Value: "table|json", Help: "json prints one event per line."},
			},
			Examples: [][2]string{
				{"sudo sinai log --since 1d --outcome denied", "What was refused since yesterday?"},
				{"sudo sinai log --follow", "Watch the agents work"},
				{"sudo sinai log --request 42 --full", "Everything about request 42"},
			},
		},
		{
			Path: []string{"ssh"}, Admin: true, Summary: "List the SSH profiles", run: sshList, Flags: []Flag{formatFlag},
			Examples: [][2]string{{"sudo sinai ssh", "Which ones are there?"}},
		},
		{
			Path: []string{"ssh", "add"}, Args: "NAME", Min: 1, Max: 1, Admin: true, Summary: "Register an SSH server to go through", run: sshAdd,
			Details: []string{"It shows the fingerprint of the server and asks whether it is the right one; from then on only that key is accepted. The private key is copied to the vault, so the agent does not need to reach it. An existing profile is replaced."},
			Flags: []Flag{
				{Name: "host", Value: "HOST", Help: "The SSH server."},
				{Name: "port", Value: "PORT", Help: "The default is 22."},
				{Name: "user", Value: "USER", Help: "The login."},
				{Name: "key", Value: "FILE", Help: "Private key. Without it, the login uses a password, which is asked for."},
				{Name: "password-stdin", Help: "Read the password, or the passphrase of the key, from standard input."},
				{Name: "fingerprint", Value: "SHA256:...", Help: "The fingerprint you expect, instead of the question."},
			},
			Examples: [][2]string{{"sudo sinai ssh add bastion --host bastion.example.com --user ana --key /home/ana/.ssh/id_ed25519", "With a private key"}},
		},
		{
			Path: []string{"ssh", "rm"}, Args: "NAME", Min: 1, Max: 1, Admin: true, Summary: "Delete an SSH profile", run: sshRemove,
			Examples: [][2]string{{"sudo sinai ssh rm bastion", "Forget bastion"}},
		},
		{
			Path: []string{"serve"}, Admin: true, Summary: "Run the service (systemd does it)", run: serve,
			Flags: []Flag{
				{Name: "data", Value: "FOLDER", Help: "Vault, connections and requests. The default is /var/lib/sinai."},
				{Name: "log", Value: "FOLDER", Help: "History. The default is /var/log/sinai."},
				{Name: "run", Value: "FOLDER", Help: "Sockets. The default is /run/sinai."},
				{Name: "admin", Value: "USER", Help: "Who commands it. The default is root; another one is only for trying Sinai out."},
			},
			Examples: [][2]string{{"sudo systemctl restart sinai", "How it is usually started"}},
		},
	}
}
