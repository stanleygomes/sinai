# Command line

<!-- Written by `make docs` from the commands themselves. Do not edit. -->

Databases for AI agents: they query, a person decides what changes, and nobody sees a password.

## For everyone, agents included

They do what the permission of the user allows, and no option goes around it.

### connections

List the databases you can use

```sh
sinai connections [options]
```

Only the ones you have permission for. ACCESS tells what you can do: read only reads; approval also proposes changes, which wait for a person; write changes rows at once, except in production, and what is hard to undo still waits.

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |

```sh
# What can I use?
sinai connections

# The same, for a program
sinai connections --format json
```

### tables

List tables, views, collections or keys

```sh
sinai tables CONNECTION [options]
```

Of Redis, 1000 keys at most: look for others with SCAN 0 MATCH pattern, in query.

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |

```sh
# Everything with rows in the connection shop
sinai tables shop
```

### describe

Show how a table is made

```sh
sinai describe CONNECTION TABLE [options]
```

Columns, primary key, indexes and foreign keys, and the CREATE statement when the server writes one. Of a MongoDB collection, the fields seen in the first 100 documents.

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |

```sh
# The table customers
sinai describe shop customers

# A table of another schema
sinai describe shop sales.orders
```

### query

Read data, without changing anything

```sh
sinai query CONNECTION STATEMENT [options]
```

One statement, in the language of the engine: SQL, the Mongo shell (db.customers.find({})) or redis-cli (GET key). With - as the statement, it comes from standard input.

What is not a read is refused before it reaches the database, and the read runs in a transaction that cannot write, where the database has one.

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |
| `--limit ROWS` | How many rows to bring: 100 by default, 1000 at most. For more, use export. |

```sh
# Five customers
sinai query shop "select name, city from customers limit 5"

# A statement from a file
sinai query shop - < report.sql

# In MongoDB
sinai query events "db.clicks.find({page: 'home'}).limit(3)"
```

### execute

Change data, or ask to

```sh
sinai execute CONNECTION STATEMENT [options]
```

Whether it runs now, waits for a person or is denied depends on the permission, and no option changes that. A change that waits gets a number and leaves with code 5; nothing ran. It expires in 15 minutes.

Several statements separated by ; run in one transaction: all of them stay, or none does. Redis takes one command per line and does not undo: if one fails while it runs, the others stay, and the error says so.

If the connection is lost while the change is being saved, the error says that it may have been saved: look at the data before you send it again.

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |
| `--wait` | When the change needs approval, wait for the answer instead of leaving with code 5. |

```sh
# Change a row
sinai execute shop "update customers set city = 'Lisbon' where id = 7"

# Ask, and wait for the person
sinai execute shop "drop table old_orders" --wait
```

### export

Save a whole table or query to a file

```sh
sinai export CONNECTION TABLE [options]
```

| Option | |
| --- | --- |
| `--out FILE` | The file to create. Without it, the rows go to standard output. An existing file is not replaced. |
| `--query STATEMENT` | Export the result of a read instead of a table. |
| `--format csv\|json` | csv is the default; json writes one object per row. |

```sh
# A whole table
sinai export shop customers --out customers.csv

# The result of a query
sinai export shop --query "select * from orders where total > 100" --format json --out big.json
```

### requests

List the changes you asked for

```sh
sinai requests [options]
```

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |

```sh
# What waits, what ran and what was refused
sinai requests
```

### request

Show one of your requests and its result

```sh
sinai request NUMBER [options]
```

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |
| `--wait` | Wait for the answer, if it still waits. |

```sh
# Wait for the answer to request 42
sinai request 42 --wait
```

### mcp

Serve an agent over the Model Context Protocol

```sh
sinai mcp
```

It speaks on standard input and output, so the agent starts it. It has the same rules as this command line. The tools are in docs/MCP.md.

```sh
# Add it to Claude Code
claude mcp add --scope user sinai -- sinai mcp

# Add it to Codex
codex mcp add sinai -- sinai mcp
```

### doctor

Check whether this machine keeps the agent out

```sh
sinai doctor
```

It looks for what would let an agent go around Sinai: a user that is root in practice (docker, lxd, sudo without a password), files open to others, another sinai earlier in the PATH.

```sh
# Run it as the user that runs the agent
sinai doctor
```

### completion

Print the completion for a shell

```sh
sinai completion bash|zsh
```

```sh
# Turn it on in this shell
source <(sinai completion bash)
```

### help

Explain a command

```sh
sinai help [COMMAND]
```

```sh
# How to query
sinai help query

# What the exit codes mean
sinai help exit-codes
```

### version

Print the version

```sh
sinai version
```

```sh
# Which version is this?
sinai version
```

## For the administrator

These need `sudo`. The service checks who calls, so an agent cannot run them.

### connections add

Register a database

```sh
sudo sinai connections add NAME [options]
```

The password is asked for, without showing it, and goes straight to the vault of the service. Nothing shows it again. There is no option to give it in the command line, because other programs can read command lines.

Nobody can use the new connection until sinai allow. It is tested at the end, and Sinai warns when the user for reads could also write.

| Option | |
| --- | --- |
| `--url URL` | Engine, user, host, port and database at once: postgres://app@db.example.com/shop. Without the password. |
| `--engine NAME` | postgres, mysql, mariadb, sqlserver, oracle, sqlite, mongodb or redis. |
| `--host HOST` | The server. The default is localhost. |
| `--port PORT` | The default is the usual one of the engine. |
| `--database NAME` | Database; service name on Oracle, number on Redis, absolute path of the file on SQLite. |
| `--user USER` | The database user for reads. The best one is a user that can only read. |
| `--write-user USER` | Another database user, only for changes that were allowed. Without it, --user is used for both. |
| `--env ENVIRONMENT` | production, test or development. The default is production, the strictest. |
| `--tls verify\|off` | verify checks the certificate of the server. off is only accepted on this machine or through SSH. |
| `--ca FILE` | PEM file with the authority that signed the certificate, when it is not a public one. |
| `--ssh PROFILE` | Go through this SSH profile (see: sinai ssh add). |
| `--option NAME=VALUE` | Particular to an engine: sid (Oracle), auth_source and replica_set (MongoDB). It can be repeated. |
| `--password-stdin` | Read the password from standard input instead of asking. With --write-user, its password is the second line. |

```sh
# PostgreSQL in production
sudo sinai connections add shop --url postgres://reader@db.example.com/shop --env production

# With another user for changes
sudo sinai connections add shop-test --url mysql://reader@localhost/shop --write-user app --env test

# A SQLite file
sudo sinai connections add notes --engine sqlite --database /srv/notes.db --env development
```

### connections edit

Change a connection

```sh
sudo sinai connections edit NAME [options]
```

Only what is given changes. When the server changes (host, port, TLS or SSH), the saved password no longer serves and is asked for again: that keeps it from being sent to a fake server. Requests that wait are cancelled.

| Option | |
| --- | --- |
| `--password` | Type the password again. |
| `--url URL` | Engine, user, host, port and database at once: postgres://app@db.example.com/shop. Without the password. |
| `--engine NAME` | postgres, mysql, mariadb, sqlserver, oracle, sqlite, mongodb or redis. |
| `--host HOST` | The server. The default is localhost. |
| `--port PORT` | The default is the usual one of the engine. |
| `--database NAME` | Database; service name on Oracle, number on Redis, absolute path of the file on SQLite. |
| `--user USER` | The database user for reads. The best one is a user that can only read. |
| `--write-user USER` | Another database user, only for changes that were allowed. Without it, --user is used for both. |
| `--env ENVIRONMENT` | production, test or development. The default is production, the strictest. |
| `--tls verify\|off` | verify checks the certificate of the server. off is only accepted on this machine or through SSH. |
| `--ca FILE` | PEM file with the authority that signed the certificate, when it is not a public one. |
| `--ssh PROFILE` | Go through this SSH profile (see: sinai ssh add). |
| `--option NAME=VALUE` | Particular to an engine: sid (Oracle), auth_source and replica_set (MongoDB). It can be repeated. |
| `--password-stdin` | Read the password from standard input instead of asking. With --write-user, its password is the second line. |

```sh
# Change the password
sudo sinai connections edit shop --password

# The server moved
sudo sinai connections edit shop --host db2.example.com
```

### connections rm

Delete a connection

```sh
sudo sinai connections rm NAME
```

Its permissions and passwords go with it. The history stays.

```sh
# Forget shop
sudo sinai connections rm shop
```

### connections test

Log in and check a connection

```sh
sudo sinai connections test NAME
```

```sh
# Does it answer? Can its reader write?
sudo sinai connections test shop
```

### connections import

Bring the connections of the old Sinai

```sh
sudo sinai connections import FILE
```

It reads the connections.toml of the desktop version. Passwords do not come: type each one with sinai connections edit NAME --password. What already exists is left alone.

```sh
# From the usual place
sudo sinai connections import ~/.config/sinai/connections.toml
```

### allow

Let a user use a connection

```sh
sudo sinai allow USER CONNECTION LEVEL
```

USER is a user of this machine: the one that runs the agent. LEVEL is read, approval or write.

read: only reads. approval: reads, and every change waits for sinai approve. write: rows change at once; CREATE, ALTER, DROP, TRUNCATE and changes without WHERE still wait. Production does not take write.

```sh
# Ana, and her agents, can read
sudo sinai allow ana shop read

# And change the test one
sudo sinai allow ana shop-test write
```

### revoke

Take a permission away

```sh
sudo sinai revoke USER CONNECTION
```

```sh
# Ana no longer sees shop
sudo sinai revoke ana shop
```

### grants

List every connection and who can use it

```sh
sudo sinai grants [options]
```

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |

```sh
# Who can do what?
sudo sinai grants
```

### pending

List the changes that wait for you

```sh
sudo sinai pending [options]
```

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |

```sh
# What are the agents asking for?
sudo sinai pending
```

### approve

Read a change, and run it

```sh
sudo sinai approve [NUMBER]
```

It shows who asked, where, and the whole statement, and runs it only after you type yes. It runs once, exactly as shown.

Without a number, it goes through everything that waits: yes runs, no refuses, Enter leaves it for later.

```sh
# Decide everything that waits
sudo sinai approve

# Look at request 42 and decide
sudo sinai approve 42
```

### reject

Refuse a change

```sh
sudo sinai reject NUMBER
```

```sh
# Say no to request 42
sudo sinai reject 42
```

### log

Read the history of everything that was asked

```sh
sudo sinai log [options]
```

Every call is there, from the command line and from MCP, also the denied ones: who, when, from which program, the connection, the whole statement and how it ended. A change is written before it runs. Nothing deletes a line; the files are in /var/log/sinai, one per month.

| Option | |
| --- | --- |
| `--since TIME` | 30m, 2h, 7d or a date. |
| `--connection NAME` | Only this connection. |
| `--user USER` | Only this user. |
| `--via cli\|mcp` | Only what came from one interface. |
| `--outcome OUTCOME` | started, done, pending, denied or failed. |
| `--search TEXT` | Only with this text in the statement, the detail or the error. |
| `--request NUMBER` | The story of one request. |
| `--limit N` | The last N events. The default is 50; 0 brings all. |
| `--full` | Show whole statements, one event after another. |
| `--follow` | Keep printing what happens. |
| `--format table\|json` | json prints one event per line. |

```sh
# What was refused since yesterday?
sudo sinai log --since 1d --outcome denied

# Watch the agents work
sudo sinai log --follow

# Everything about request 42
sudo sinai log --request 42 --full
```

### ssh

List the SSH profiles

```sh
sudo sinai ssh [options]
```

| Option | |
| --- | --- |
| `--format table\|json\|csv` | How to print. The default is table; json is the one for programs. |

```sh
# Which ones are there?
sudo sinai ssh
```

### ssh add

Register an SSH server to go through

```sh
sudo sinai ssh add NAME [options]
```

It shows the fingerprint of the server and asks whether it is the right one; from then on only that key is accepted. The private key is copied to the vault, so the agent does not need to reach it. An existing profile is replaced.

| Option | |
| --- | --- |
| `--host HOST` | The SSH server. |
| `--port PORT` | The default is 22. |
| `--user USER` | The login. |
| `--key FILE` | Private key. Without it, the login uses a password, which is asked for. |
| `--password-stdin` | Read the password, or the passphrase of the key, from standard input. |
| `--fingerprint SHA256:...` | The fingerprint you expect, instead of the question. |

```sh
# With a private key
sudo sinai ssh add bastion --host bastion.example.com --user ana --key /home/ana/.ssh/id_ed25519
```

### ssh rm

Delete an SSH profile

```sh
sudo sinai ssh rm NAME
```

```sh
# Forget bastion
sudo sinai ssh rm bastion
```

### serve

Run the service (systemd does it)

```sh
sudo sinai serve [options]
```

| Option | |
| --- | --- |
| `--data FOLDER` | Vault, connections and requests. The default is /var/lib/sinai. |
| `--log FOLDER` | History. The default is /var/log/sinai. |
| `--run FOLDER` | Sockets. The default is /run/sinai. |
| `--admin USER` | Who commands it. The default is root; another one is only for trying Sinai out. |

```sh
# How it is usually started
sudo systemctl restart sinai
```

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | it worked |
| 1 | another failure |
| 2 | wrong command line |
| 3 | no such connection, table or request, or no permission to see it |
| 4 | denied: the permission does not allow it, or it needs sudo |
| 5 | nothing ran: the change waits for approval |
| 6 | the database refused the statement |
| 7 | the database did not answer, or took too long |
| 8 | the Sinai service is not running |
