# Sinai

Acesso a bancos para agentes de IA: serviço, CLI e MCP em Go, só Linux. O
dono não lê Go: **qualidade é o que a máquina checa**.

## Docs

[Plano](docs/PLAN.md) · [Segurança](docs/SECURITY.md)

## Premissas

- **A senha entra e não sai.** Nenhum comando, erro, log ou ferramenta mostra
  uma senha salva. `Secret.Reveal` só em quem faz login (tem teste).
- **Regra mora no serviço** (`internal/core`). CLI e MCP só traduzem: nada que
  dependa do cliente se comportar.
- **Na dúvida, não é leitura.** O que o classificador não conhece pede
  aprovação ou é negado. Não existe `--yes`.
- **O visual é só para gente.** Cor, tabela e cartão moram em
  `internal/cli/look` e só aparecem num terminal; programa e agente recebem
  texto puro. Texto de fora passa por `escape.Visible` antes de ser pintado.
- **Nada roda sem entrar no histórico.**
- **Camadas:** a tabela de quem importa quem está em `tests/arch`. Banco novo
  é um pacote em `internal/engine`, uma linha em `engine/all` e passar na
  bateria de `tests/engines`. Só `engine/` cita banco pelo nome.
- **Nunca copiar nem consultar código do dbdelve** nem de projeto GPL.

## Código

- Sem `panic`. Função até 60 linhas, arquivo até 400, exportado documentado.
- Biblioteca nova: motivo no commit, licença compatível com MIT. Sem ORM, sem
  framework de CLI.
- Mudou comando ou ferramenta: `make docs`.
- Código, CLI, MCP e README em inglês simples.

## Testes

- `make check` antes de cada commit. Mexeu num banco, o teste dele. Mexeu em
  permissão, socket ou instalador, `make attack`.
- **Nunca contra os bancos do dono:** contêiner descartável, e o Oracle nunca
  junto com o SQL Server.

## Git

- Conventional Commits em português, imperativo, linha até 72 caracteres, sem
  emoji, sem `Co-Authored-By`. Um commit por mudança.
- `master` sempre verde. Push só quando o dono pedir, nunca `--force`.
