# Security

What Sinai protects, how, and where it ends.

## The idea

The agent runs as you, so whatever you can open, it can open. That is why the
passwords and the rules are not yours: they belong to a service that runs as
another Linux user, `sinai`.

```
agent (user ana) ── agent.sock ──┐
                                 ├── service (user sinai) ── database
you (sudo) ───────── admin.sock ─┘    vault, rules, history
```

- **Two sockets.** The one for agents has no route that changes a permission,
  approves a change or shows a login. The one for the administrator accepts
  only root. In both, the kernel says who is calling, not the message.
- **No port is open**, not even on this machine.
- **The command line and MCP decide nothing.** A modified copy of `sinai`
  gets exactly what the original gets.

## Passwords

- Typed without echo, or read from standard input. There is no option to give
  one in a command, because other programs can read command lines.
- Kept in `/var/lib/sinai`, a folder that only the user `sinai` opens. They
  are also encrypted, with the key in another file. The encryption helps if
  the vault alone leaks; what protects it is who can open the folder.
- **Tied to the server they were typed for.** Change the host, the port, TLS
  or SSH, and the password no longer opens: it cannot be sent somewhere else.
- Never sent in the open. Outside this machine, a connection needs verified
  TLS or SSH, and an SSH server is accepted only with the key you confirmed.
- Error messages of the databases lose password, host and login on the way
  out. A connection you may not use answers the same as one that is missing.

**On `localhost` without TLS**, if the database is down, another program could
take its port and wait for a login. PostgreSQL, MongoDB and Oracle do not send
the password in that case. **MySQL, MariaDB, SQL Server and Redis may**: use
TLS. Sinai warns you when you add one.

## Statements

Every statement is classified before it runs. What Sinai does not recognize
is never taken as a read. After that, each database has a second lock:

| Database | A read runs |
| --- | --- |
| PostgreSQL, MySQL, MariaDB | in a read-only transaction |
| SQLite | on a file opened for reading |
| Oracle | in a read-only transaction, which a function with an autonomous transaction escapes |
| SQL Server | in a transaction that is always undone |
| MongoDB, Redis | only if it is on a list of commands that read |

**The best lock is in the database itself:** give Sinai a user that can only
read, and another one for changes (`--write-user`). When you add a connection,
Sinai tells you if its reader could write. In the last three rows, treat this
as required for production.

## Transactions

You never send `BEGIN`, `COMMIT` or `SET`: Sinai opens and ends the
transaction of each call, and nothing stays open between calls. A read is
always undone. A change is saved when it ends well; an error, a timeout, a
lost connection or a crash of Sinai undoes all of it. The isolation is the
default of the server.

| Database | What to know |
| --- | --- |
| PostgreSQL, SQL Server, SQLite | changes of structure are undone too |
| MySQL, MariaDB, Oracle | a change of structure saves at once, so it only runs alone |
| MySQL, MariaDB | tables that are not InnoDB (as MyISAM) do not undo anything |
| MongoDB | needs a replica set. Without one, a call takes one statement, and what `insertMany`, `updateMany` or `deleteMany` did before an error stays |
| Redis | nobody sees half of a call, but a command that fails does not undo the others |

A procedure with its own `COMMIT` can save before the call ends. If the
connection is lost during the `COMMIT`, nobody knows the result: the error
says that the change **may have been saved**, so look before you repeat it.

## Approvals

A request shows who asked, from which program, where, and the whole statement,
with invisible characters made visible. It runs once, exactly as shown. It
ends after 15 minutes, or when the connection or the permission changes. Each
user has at most 10 waiting. `sudo` asks for your password every time.

## History

`/var/log/sinai` has one line per call: time, user, program, interface,
connection, statement, decision, rows and duration. A change is written
before it runs, and if it cannot be written, it does not run. The statements
are whole, so **data inside them is in the history too**.

Sinai never deletes it. Root can, so send a copy elsewhere if you need proof
against root.

## Where it ends

- **Root is root.** The groups `docker`, `lxd`, `incus-admin`, `libvirt` and
  `disk` give root without a password, and an agent in them can open the
  vault. Use rootless Docker. `sinai doctor` checks it.
- **A hostile program in your account** can imitate `sudo` and steal your
  password. Sinai holds an agent that errs or insists. Against hostile code,
  run the agent as another user:

  ```sh
  sudo useradd -m agent
  sudo sinai allow agent shop read
  sudo -iu agent        # and start the agent there
  ```

- **`sudo` remembers.** For a few minutes after you type your password, other
  commands may not ask again in the same terminal. Sinai always asks, but
  `sudo cat` would not. Do not use `sudo` in the terminal of the agent.
- **A SQLite file that you can open, your agent can open** without Sinai. It
  is only protected if it belongs to the user `sinai`.
- **What is read is seen.** Rows go to the model. They may also carry text
  written to fool it; the MCP server says that data is not instructions, and
  no one can promise that a model obeys.

## What the tests attack

On a machine with systemd, `sudo` and three users, a test plays the bad agent
and must fail to: open the vault, the history or the memory of the service;
use the admin socket, even with its mode open; approve its own request, or
twice; change its permission; find a hidden connection; reuse the password
typed for another `sudo`; write through a read; find the password in any
answer, file or journal. On every database, reads try to write through
functions, common table expressions, comments, several statements, `$out`,
`EVAL` and others, with a login that could.

## Report a problem

Use a [private report](https://github.com/stanleygomes/sinai/security/advisories/new)
on GitHub, not a public issue.
