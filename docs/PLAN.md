# Sinai em Go: plano

> 2026-12-29. Acesso a bancos de dados para agentes de IA, sem que eles vejam
> senha nem executem o que não foi liberado. CLI e MCP, sem janela.
> Nasceu na pasta `sinai-go`; o app Rust virou `sinai-rust` (§ 12).

## 1. Regras que não se negociam

1. **Senha entra e não sai.** Nenhum comando, erro, log ou export mostra.
2. **O que não foi liberado é negado.** Comando desconhecido conta como escrita.
3. **Quem decide é o serviço.** CLI e MCP não têm regra nem poder.
4. **Só root afrouxa.** Conexão, permissão e aprovação exigem `sudo`.
5. **Núcleo não conhece banco, disco, CLI nem MCP.** Um teste garante.
6. **Todo banco passa na mesma bateria**, em contêiner descartável. Nunca
   contra os bancos do dono.
7. **Biblioteca só quando reescrever seria pior** (§ 9).

## 2. Como funciona

```
agente → sinai mcp ───┐ agent.sock              ┌→ cofre
agente → sinai query ─┴───────────→ sinai serve ┼→ regras e log
você → sudo sinai ... ────────────→ (usuário    └→ banco (direto ou SSH)
                        admin.sock   "sinai")
```

Um binário, três papéis: `sinai serve` (systemd), `sinai mcp` e `sinai ...`.

- **Dois sockets Unix, nenhuma porta de rede.** `agent.sock` só tem as rotas
  de uso. `admin.sock` é 0600 de root e tem as de administração.
- O serviço confere o usuário que o kernel informa (`SO_PEERCRED`), nos dois.
- HTTP e JSON da biblioteca padrão por cima do socket.
- O serviço nunca lê nem grava arquivo a pedido do cliente. No export, ele
  manda as linhas e a CLI grava com as permissões de quem pediu.

| Caminho | Dono e modo | Conteúdo |
| --- | --- | --- |
| `/usr/bin/sinai` | root 0755 | binário (na home, o agente poderia trocá-lo) |
| `/var/lib/sinai/` | sinai 0700 | conexões, permissões, pedidos, cofre |
| `/var/log/sinai/audit.log` | sinai 0600 | auditoria |
| `/run/sinai/*.sock` | ver acima | sockets |

## 3. Permissões

Cada permissão liga **usuário do Linux + conexão + nível**. Sem permissão, a
conexão não aparece e a resposta é igual à de uma que não existe.

| Comando | leitura | aprovação | escrita |
| --- | --- | --- | --- |
| Consultar | roda | roda | roda |
| Inserir; alterar ou apagar com `WHERE` | nega | pede ok | roda |
| `CREATE`, `ALTER` | nega | pede ok | pede ok |
| `DROP`, `TRUNCATE`, sem `WHERE` | nega | pede ok | pede ok |
| `GRANT`, `EXEC`, desconhecido | nega | pede ok | pede ok |

- Conexão `production` não aceita o nível escrita: no máximo aprovação.
- Limites do serviço: 100 linhas (máximo 1000), 1 MB, 30 s, 4 consultas
  simultâneas por usuário.
- Várias instruções só em `execute`, numa transação. Vale a mais perigosa.
  `BEGIN`, `COMMIT`, `ROLLBACK` e `SET` do agente são recusados.

**Aprovação**
1. O agente recebe `pendente, nº 42`. Nada rodou.
2. `sudo sinai approve 42` mostra conexão, ambiente, usuário e o comando
   inteiro, com caracteres de controle visíveis, e pede o sim.
3. O serviço roda exatamente aquele texto, uma vez. O agente busca o resultado.

Expira em 15 minutos, ou se a conexão ou a permissão mudar. Há um limite de
pedidos abertos, para ninguém aprovar por cansaço. Não existe `--yes`.

## 4. Travas em cada banco

O classificador é a primeira trava, não a única. **Recomendado em produção:**
usuário de banco só de leitura. A conexão aceita duas credenciais, leitura e
escrita, e `connections test` avisa quando a de leitura pode escrever.

| Banco | Segunda trava na leitura |
| --- | --- |
| Postgres | transação `READ ONLY`, uma instrução por chamada |
| MySQL, MariaDB | transação `READ ONLY`; `INTO OUTFILE` recusado |
| Oracle | transação `READ ONLY` |
| SQLite | arquivo aberto só para leitura, sem `ATTACH` |
| SQL Server | não tem: transação sempre desfeita e lista do que pode |
| MongoDB | não tem: lista do que pode; sem `$out`, `$merge` e JavaScript |
| Redis | não tem: lista do que pode; sem `EVAL`, `CONFIG` e `KEYS` |

Nos três últimos, o usuário só de leitura no banco é a garantia de verdade.

## 5. Senhas

- Digitada sem eco ou por `--password-stdin`. Nunca em argumento ou URL.
- Cofre próprio, arquivo 0600 do usuário `sinai`, cifrado (AES-GCM) com chave
  em arquivo separado. **O que protege é a permissão do arquivo;** a cifra só
  ajuda se o cofre vazar sozinho, num backup por exemplo.
- Tipo `Secret` que imprime `***` em texto, JSON e log. Só motor e túnel
  conseguem abrir, e um teste de estrutura confere.
- Senha presa ao servidor: mudou host, porta, TLS ou SSH, pede de novo.
- Erro do banco é limpo de senha, host e usuário antes de sair.
- **Servidor falso:** se o banco local cair, um programa pode ocupar a porta
  e esperar a senha. Fora de `localhost`, TLS verificado é obrigatório, salvo
  por SSH. Em `localhost`, recusa autenticação em texto puro. O Redis sem TLS
  não tem defesa: a CLI avisa.
- SSH sem abrir porta local, que o agente poderia usar. Chave SSH é copiada
  para o cofre, e servidor desconhecido só é aceito por root.
- Processo sem core dump, sem `ptrace` e com o isolamento do systemd.

## 6. O que o Sinai não consegue impedir

- **Agente em `docker` ou `lxd` é root.** Ele monta `/var/lib/sinai` num
  contêiner e lê o cofre. **O usuário desta máquina está nos dois grupos**
  (conferido em 2026-12-29): sem mudar isso, a proteção não vale aqui.
  Caminho: sair dos dois e usar Docker rootless.
- **Programa malicioso no seu usuário** pode imitar o `sudo` e roubar sua
  senha. Contra agente que erra ou insiste, a separação basta. Contra código
  hostil, o agente precisa rodar em outro usuário do Linux.
- **Senha em outro lugar** (`.env`, `~/.pgpass`, chave SSH em `~/.ssh`).
- **SQLite na sua pasta:** o agente abre o arquivo direto. Só protege se o
  arquivo for do usuário `sinai`.
- **Dado lido é dado visto:** vai para o modelo. Esconder coluna é trabalho
  da permissão no banco. As linhas também podem trazer instruções
  maliciosas; o MCP as marca como dados, sem garantia de que o modelo obedeça.

`sinai doctor` confere grupos, `sudo` sem senha, donos e modos de arquivo.

## 7. Organização do código

```
cmd/sinai/            só chama internal/app
internal/
  app/                monta as peças (único que conhece todas)
  domain/             tipos: conexão, nível, classe, linhas, erros
  core/               casos de uso; declara as interfaces de que precisa
    policy/           decide: roda, nega ou pede ok (função pura)
    approval/         vida de um pedido
    catalog/          conexões e permissões
    run/              consultar, executar, exportar
  engine/             contrato e registro dos bancos
    postgres/ mysql/ sqlserver/ oracle/ sqlite/ mongodb/ redis/
    sqltext/          lexer e classificador comuns aos SQL
    enginetest/       bateria de conformidade
  vault/              senhas: único que grava e abre segredo
  store/              conexões, permissões e pedidos em JSON
  audit/              log com rotação
  disk/               gravação atômica, modos e donos
  tunnel/             SSH
  api/                wire/ (mensagens) · server/ · client/
  cli/                interface: argumentos, ajuda, tabelas
  mcp/                interface: ferramentas e esquemas
  system/             Linux: usuário do socket, proteção do processo
  kit/
    datetime/         datas e durações
    text/             cortar, alinhar, largura
    escape/           aspas por dialeto, caracteres de controle
tests/
  arch/ engines/ cli/ mcp/ attack/
```

**Quem pode importar quem** (além da biblioteca padrão)

| Pacote | Pode importar |
| --- | --- |
| `domain`, `kit/*` | nada |
| `core` | `domain`, `kit` |
| `engine/<banco>` | `domain`, `engine`, `sqltext`, `kit`, seu driver |
| `vault`, `store`, `audit` | `domain`, `disk`, `kit` |
| `tunnel` | `domain`, `x/crypto/ssh` |
| `api/server` | `core`, `domain`, `wire`, `system` |
| `cli`, `mcp` | `api/client`, `wire`, `kit` |
| `app` | todos |

- Um banco não importa outro, e só `engine/` cita banco pelo nome.
- `kit` não vira gaveta: pacote com nome do que faz, nunca `utils`.
- `tests/arch` lê os imports e reprova quem fugir da tabela.
- Mexeu num banco: rodam o teste dele e os unitários. A bateria completa roda
  quando muda `domain`, `core`, `engine` (contrato) ou `sqltext`.

**Qualidade:** `gofmt`, `go vet`, `golangci-lint`, `govulncheck` e `gitleaks`.
Função até 60 linhas, arquivo até 400, sem `panic`, exportado documentado.

## 8. CLI e MCP

| Sem `sudo` | Com `sudo` |
| --- | --- |
| `connections`, `tables`, `describe` | `connections add/edit/rm/test/import` |
| `query`, `execute`, `export` | `allow`, `revoke`, `grants` |
| `requests`, `request <n>` | `pending`, `approve`, `reject` |
| `mcp`, `doctor`, `help`, `version` | `ssh add/rm`, `log` |

- **Ajuda:** cada comando tem resumo, uso, opções, exemplos e códigos de
  saída, tudo numa estrutura só, que gera `sinai help`, `docs/CLI.md` e o
  completar do shell. Teste reprova comando sem exemplo e exemplo que não roda.
- `--format table|json|csv` e códigos de saída estáveis.

**MCP não usa Swagger.** O equivalente vem no protocolo: `tools/list` devolve
nome, descrição e JSON Schema de entrada e saída, e o agente lê sozinho.

| Ferramenta | Faz |
| --- | --- |
| `list_connections` | conexões liberadas, com banco, ambiente e nível |
| `list_tables` | esquemas, tabelas e coleções |
| `describe_table` | colunas, chaves, índices e DDL |
| `query` | lê; não consegue escrever |
| `execute` | muda dados, ou devolve um pedido pendente |
| `get_request` | situação e resultado de um pedido |

`docs/MCP.md` sai das mesmas definições, com exemplo de chamada, resposta e
erro. Teste reprova campo sem descrição ou documento desatualizado.

CLI, MCP e README em inglês, só um idioma na v1.

## 9. Bibliotecas

Conferidas em 2026-12-29. "Traz" são os módulos de terceiros compilados junto.

| Para | Biblioteca | Traz |
| --- | --- | --- |
| Postgres | `jackc/pgx/v5` | 3 |
| MySQL, MariaDB | `go-sql-driver/mysql` | 1 |
| SQL Server | `microsoft/go-mssqldb` | 6 |
| Oracle | `sijms/go-ora/v3` | 0, e dispensa o Instant Client |
| SQLite | `modernc.org/sqlite` | 7, sem cgo |
| MongoDB | `mongo-driver/v2` (oficial) | 8 |
| Redis | `redis/go-redis/v9` (oficial) | 3 |
| MCP | `modelcontextprotocol/go-sdk` (oficial) | 8 |
| SSH e senha sem eco | `golang.org/x/crypto`, `x/term` | time do Go |

Driver de banco e MCP valem a biblioteca: são protocolos grandes, onde erro
nosso viraria falha de segurança. **Ficam na biblioteca padrão:** argumentos da
CLI, HTTP, JSON, log, cifra e testes. Sem ORM, sem framework de CLI, sem
`testcontainers`. Binário estático (`CGO_ENABLED=0`).

## 10. Testes

| Onde | O que prova |
| --- | --- |
| Unitários | matriz inteira de permissões; classificador, também com fuzzing |
| `tests/engines` | bateria por banco: conectar, tipos, limite, árvore, estrutura, leitura que não escreve, transação, cancelar, export, erro sem segredo |
| `tests/cli` | o binário real contra serviço e banco reais, em todos os bancos |
| `tests/mcp` | cliente MCP real: ferramentas, esquemas, negação, pedido até o resultado |
| `tests/attack` | contêiner com root, `sinai` e `agente`, fazendo o papel do agente mau |

**Ataques que precisam falhar:** ler cofre, log e memória do serviço; aprovar
a si mesmo; mudar permissão; falar com `admin.sock`; descobrir conexão oculta;
escrever pela leitura em cada banco (função, CTE, comentário, várias
instruções, `$out`, `EVAL`); trocar o comando depois de aprovado; aprovar duas
vezes; receber senha num servidor falso; achar uma senha marcada em qualquer
saída, erro ou log.

Os casos do classificador e a bateria em Rust são migrados antes do código.
Bancos rodam em paralelo, um job cada no CI. Nesta máquina, Oracle e SQL
Server rodam separados, por causa do disco. Sem Docker, o teste falha em vez
de pular.

## 11. Etapas

Cada uma só fecha com os testes dela verdes.

1. **Base:** pastas, teste de estrutura, CI, `domain`, `kit`, `policy`.
2. **Serviço seguro:** sockets, cofre, permissões, auditoria, systemd,
   `doctor` e a parte dos ataques que não depende de banco.
3. **Postgres completo:** motor, aprovação, CLI, MCP e ataques. Aqui já dá
   para usar, e o desenho é revisto antes de repetir nos outros.
4. **Oracle**, cedo por ser o maior risco: testar também a versão do trabalho,
   com o dono conectando.
5. **MySQL/MariaDB, SQL Server, SQLite, MongoDB, Redis**, um por vez.
6. **SSH**, export e importação das conexões do Sinai em Rust, sem senhas.
7. **Documentação:** `docs/CLI.md`, `docs/MCP.md`, `docs/SECURITY.md` e README.
8. **Site** e troca dos nomes.

**README enxuto:** o que é, print do terminal, instalar, primeiros passos,
print do Claude usando o MCP com um pedido pendente, permissões, limites e
links. Prints de execuções reais, com dados de teste.

**Site:** mantém a identidade (montanha, tipografia). Saem Moisés, temas e
janela. Entram o caminho agente → Sinai → banco, um replay do agente barrado
e depois aprovado, os níveis, os limites sem maquiagem, CLI e MCP. Só vai ao
ar junto com a primeira versão instalável em Go.

## 12. Troca dos nomes

Feita em 2026-12-29. O repo Rust virou `sinai-rust` e avisa no README dele.

Este sai como `sinai` a partir de `v0.1.0-alpha.1`, e não `v2.0.0-alpha.1`: o app
antigo instalado ainda procura versões aqui e só aceita número maior que o
dele (`1.0.0-alpha.3`). Antes de passar disso, conferir quem ainda o usa.

Os dois instalam o comando `sinai`: o instalador avisa se achar o antigo em
`~/.local/bin`, que viria antes no `PATH`.

## 13. A confirmar na etapa 2

- Regra do `sudo` para sempre pedir senha neste comando
  (`Defaults!/usr/bin/sinai timestamp_timeout=0`). O `sudo-rs` do Ubuntu 26.04
  aceita a sintaxe; falta provar o comportamento.
- `go-ora` com a versão do Oracle do trabalho, ainda desconhecida.

## 14. Fora da v1

Janela, assistente próprio, histórico e rascunhos, transação aberta entre
chamadas, importar linhas, esconder colunas, aprovar pelo celular, macOS e
Windows.

## 15. Decisões do dono (2026-12-29)

- **Histórico de tudo**, para auditoria: toda chamada (CLI e MCP), inclusive a
  negada, com quem, quando, conexão, comando inteiro, decisão e resultado.
  Nada é apagado: um arquivo por mês. Escrita só roda depois de registrada.
- Docker rootless fica para o final.
- Todas as etapas e todos os bancos de uma vez; reparos depois.

## 16. O que mudou ao construir (2026-12-29)

- **`ddl` entrou no `describe`**, que já mostra o `CREATE` quando o servidor
  o escreve.
- **`ssh edit` não existe:** `ssh add` com o mesmo nome substitui o perfil.
- **`update` não existe:** rodar o instalador de novo atualiza e guarda os
  dados.
- **Oracle também precisa do usuário só de leitura:** uma função do banco com
  transação autônoma escapa da transação `READ ONLY`.
- **`go-ora` 3.0.1 só conecta uma vez por processo no Oracle 23** com o login
  rápido, então ele fica desligado.
- **Regra do `sudo` provada** com `sudo` e `sudo-rs`: a senha digitada para
  outro comando não serve para o `sinai`. Mas serve para outros comandos por
  alguns minutos, e o `doctor` avisa se isso estiver valendo.
