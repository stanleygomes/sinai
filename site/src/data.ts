export const REPO = "https://github.com/stanleygomes/sinai";
export const INSTALL =
  "curl -fsSL https://raw.githubusercontent.com/stanleygomes/sinai/master/bin/install.sh -o install.sh && sudo sh install.sh";

export const WINDOWS = [
  { id: "mountain", name: "mountain" },
  { id: "gate", name: "gate" },
  { id: "approve", name: "approve" },
  { id: "levels", name: "levels" },
  { id: "log", name: "log" },
  { id: "mcp", name: "mcp" },
  { id: "databases", name: "databases" },
  { id: "cli", name: "cli" },
  { id: "limits", name: "limits" },
  { id: "install", name: "install" },
] as const;

export const ENGINES: [file: string, name: string, lock: string][] = [
  ["postgres", "PostgreSQL", "read-only transaction"],
  ["mysql", "MySQL", "read-only transaction"],
  ["mariadb", "MariaDB", "read-only transaction"],
  ["sqlserver", "SQL Server", "always rolled back"],
  ["oracle", "Oracle", "read-only transaction"],
  ["sqlite", "SQLite", "file open for reading"],
  ["mongodb", "MongoDB", "list of what reads"],
  ["redis", "Redis", "list of what reads"],
];

export const CONNECT: [client: string, cmd: string][] = [
  ["Claude Code", "claude mcp add --scope user sinai -- sinai mcp"],
  ["Codex", "codex mcp add sinai -- sinai mcp"],
];

/** As ferramentas do `sinai mcp` (docs/MCP.md). */
export const TOOLS: [name: string, does: string, asks?: true][] = [
  ["list_connections", "The databases this user may use, and how far."],
  ["list_tables", "Tables, views, collections or keys."],
  ["describe_table", "Columns, keys, indexes and links."],
  ["query", "Runs one statement that reads. It cannot write."],
  ["execute", "Asks for a change: it runs, waits or is denied.", true],
  ["get_request", "Follows a change until you decide."],
];

/** A mesma tabela de internal/core/policy. */
export type Level = "read" | "approval" | "write";
export type Verdict = "runs" | "waits" | "denied";
export const LEVELS: [Level, string][] = [
  ["read", "Looks, and nothing else."],
  ["approval", "Looks, and proposes changes."],
  ["write", "Changes rows on its own. Never in production."],
];
export const STATEMENTS: [sql: string, verdicts: Record<Level, Verdict>][] = [
  ["select name from customers", { read: "runs", approval: "runs", write: "runs" }],
  ["insert into customers values (6, 'Fábio')", { read: "denied", approval: "waits", write: "runs" }],
  ["update orders set status = 'paid' where id = 103", { read: "denied", approval: "waits", write: "runs" }],
  ["delete from orders", { read: "denied", approval: "waits", write: "waits" }],
  ["drop table orders", { read: "denied", approval: "waits", write: "waits" }],
];

/** Histórico da loja de demonstração, com os comandos encurtados. */
export type Entry = { time: string; via: "cli" | "mcp"; action: string; outcome: "done" | "pending" | "denied" | "started"; note?: string; text: string };
export const LOG: Entry[] = [
  { time: "08:52:12", via: "mcp", action: "tables", outcome: "done", note: "2 rows", text: "" },
  { time: "08:52:13", via: "mcp", action: "describe", outcome: "done", text: "customers" },
  { time: "08:52:14", via: "mcp", action: "query", outcome: "done", note: "1 row", text: "select id, name, city, since from customers where city is null" },
  { time: "08:52:15", via: "mcp", action: "execute", outcome: "pending", note: "#5", text: "update customers set city = 'Faro' where id = 4" },
  { time: "08:52:21", via: "cli", action: "approve", outcome: "started", note: "#5", text: "update customers set city = 'Faro' where id = 4" },
  { time: "08:52:21", via: "cli", action: "approve", outcome: "done", note: "#5, 1 row", text: "update customers set city = 'Faro' where id = 4" },
  { time: "08:55:15", via: "cli", action: "query", outcome: "denied", text: "delete from orders" },
];

export type Command = { name: string; cmd: string; does: string; out: string };

/** Saídas copiadas da CLI de verdade; `#` marca um comentário nosso. */
export const COMMANDS: Command[] = [
  { name: "sinai connections", cmd: "sinai connections", does: "See what you may use", out: "NAME  ENGINE    DATABASE  ENVIRONMENT  ACCESS\n────  ────────  ────────  ───────────  ────────\nshop  postgres  shop      production   approval" },
  { name: "sinai describe", cmd: "sinai describe shop orders", does: "See how a table is made", out: "COLUMN       TYPE           KEY  NULL\n───────────  ─────────────  ───  ────\nid           integer        yes\ncustomer_id  integer\ntotal        numeric(10,2)\nstatus       text\n\nunique index orders_pkey (id)\norders_customer_id_fkey (customer_id) points to customers (id)" },
  { name: "sinai query", cmd: "sinai query shop 'select id, name, city from customers limit 3'", does: "Read, and only read", out: "id  name         city\n──  ───────────  ──────\n 1  Ana Duarte   Lisbon\n 2  Bruno Alves  Porto\n 3  Carla Nunes  Braga\n3 rows" },
  { name: "sinai execute", cmd: "sinai execute shop \"update orders set status = 'paid' where id = 103\"", does: "Ask for a change", out: "Request 6 is pending: nothing changed yet.\nIt needs approval (change, on production). A person approves it with: sudo sinai approve 6\nIt expires at 2026-12-29 09:10:15." },
  { name: "sinai export", cmd: "sinai export shop customers --out customers.csv", does: "Take a whole table", out: "5 rows written to customers.csv" },
  { name: "sinai connections add", cmd: "sudo sinai connections add shop --url postgres://reader@localhost/shop", does: "Hand over a password, once", out: "Password:\nshop saved (postgres, production).\nshop answers.\nNobody can use it yet: sudo sinai allow USER shop read" },
  { name: "sinai allow", cmd: "sudo sinai allow ana shop approval", does: "Say how far a user goes", out: "ana has approval on shop." },
  { name: "sinai approve", cmd: "sudo sinai approve 7", does: "Read a change, then decide", out: "Request 7, from ana (zsh > claude)\nOn shop, PRODUCTION\nIt needs approval (change, on production)\n\n    delete from orders where status = 'cancelled'\n\nRun it? Type yes: yes\ndone, 1 row" },
  { name: "sinai log", cmd: "sudo sinai log --limit 3", does: "Read everything that was asked", out: "2026-12-29 08:55:30  ana/cli   execute  shop  pending #7      delete from orders where status = 'cancelled'\n2026-12-29 08:55:30  root/cli  approve  shop  started #7      delete from orders where status = 'cancelled'\n2026-12-29 08:55:30  root/cli  approve  shop  done #7, 1 row  delete from orders where status = 'cancelled'" },
  { name: "sinai doctor", cmd: "sinai doctor", does: "Look for ways around it", out: "BAD  ana is in the group docker, which gives root without a password\n     sudo gpasswd -d ana docker, then log in again (for docker, there is a rootless mode)\nok   sudo asks for a password\nok   the vault is closed to you\nok   the history is closed to you\nok   the admin socket is closed to you\nok   the service answers" },
];

export const LIMITS: [string, string][] = [
  ["Root is root", "An agent in the docker group, or with sudo that asks nothing, can open the vault. sinai doctor finds it, and tells you how to close it."],
  ["Hostile code is another game", "A program in your account can imitate sudo and steal your password. For agents you do not trust, use another Linux user."],
  ["What was read was seen", "Rows go to the model. Hide columns in the database, and give Sinai a user that can only read."],
  ["A password left elsewhere", "If it is also in a .env file, Sinai is not guarding it."],
];
