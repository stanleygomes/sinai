# Sinai

Databases for AI agents. The agent queries, a person decides what changes,
and nobody sees a password.

![Three commands: list the databases, read, and ask for a change that waits](docs/images/terminal.png)

Sinai is a small Linux service that keeps your connections. Agents reach it
through [MCP](docs/MCP.md) or the [command line](docs/CLI.md), and both obey
the same rules, because the rules live in the service.

- **Passwords stay in.** They are typed once, sealed in a vault that only the
  service opens, and no command, error or log shows them.
- **You choose what each user can do**, per connection: `read`, `approval` or
  `write`. Production never takes `write`.
- **Changes wait for you.** The agent gets a number, you read the exact
  statement and approve it with your own password.
- **Everything is written down**, refusals included.

PostgreSQL, MySQL, MariaDB, SQL Server, Oracle, SQLite, MongoDB and Redis.

> [!NOTE]
> Alpha. Expect rough edges, and please report them.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/stanleygomes/sinai/master/bin/install.sh -o install.sh
sudo sh install.sh
```

It needs systemd. From a clone: `make install`.

## Use

```sh
sudo sinai connections add shop --url postgres://reader@db.example.com/shop --env production
sudo sinai allow ana shop approval               # ana runs the agent

claude mcp add --scope user sinai -- sinai mcp   # as ana; or codex mcp add sinai -- sinai mcp
sinai doctor                                     # as ana: can the agent go around it?
```

![Claude asks for a change through MCP, and it runs after the approval](docs/images/claude.png)

```sh
sudo sinai pending          # what waits for you
sudo sinai approve          # one by one: who, where and the whole statement
sudo sinai log --follow     # watch the agents work
```

No database at hand? `sh bin/demo.sh` starts one with an invented shop.

## What each level does

| | `read` | `approval` | `write` |
| --- | --- | --- | --- |
| Read | runs | runs | runs |
| Insert, update or delete some rows | denied | waits for you | runs |
| Create, alter, drop, truncate, or no `WHERE` | denied | waits for you | waits for you |

## What it cannot stop

- An agent whose user is root in practice (`docker` group, `sudo` without a
  password). `sinai doctor` finds it.
- A password that is also somewhere else, as in a `.env` file.
- What the agent reads, it has read. Hide columns in the database.

The rest is in [SECURITY.md](docs/SECURITY.md): how it works, what was
attacked in the tests, and how to run agents as another user.

## Develop

`make check` needs only Go. `make engines`, `sqlserver`, `oracle` and `attack`
use disposable Docker containers. The rules of the code are in
[AGENTS.md](AGENTS.md).

[MIT](LICENSE)
