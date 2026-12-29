# Site do Sinai

Página de apresentação (React + Tailwind 4 + Vite), no visual noemi-ui. Só
`react` e `react-dom` vão para o navegador; animação é CSS, canvas e
`IntersectionObserver`.

```sh
npm install
npm run dev      # http://localhost:5173
npm run build    # confere os tipos e gera dist/
```

- `src/data.ts`: comandos, níveis, histórico e links. As saídas são da CLI
  real, com a loja de `bin/demo.sh`; os nomes de usuário foram trocados.
- A tabela de níveis repete a de `internal/core/policy`.

Sobe à mão, com o `dist/` pronto (projeto `sinai-client` na Vercel), junto com
uma versão instalável: a página promete o instalador.
