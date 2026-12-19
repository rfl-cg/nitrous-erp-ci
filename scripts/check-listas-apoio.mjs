#!/usr/bin/env node
// Guarda do DUP-115 (regra 8): lista de apoio que já tem gancho em apps/web/src/lib/listas-apoio.ts não volta a ser
// copiada nas telas. Um `useQuery(` (ou `useInfiniteQuery(`/`useSuspenseQuery(`) cujo argumento faz `GET` numa rota de
// `ROTAS` reprova fora das exceções. Antes, `GET("/funcionarios", { per_page: 200 })` estava em 11 telas sob 3 chaves.
// Fora desta regra: busca por texto (`BuscaSelect`, sem `useQuery`) e lista paginada (`useListaPaginada`) da própria rota.
// DUP-264: a busca por texto de cliente, de transportadora e de fornecedor tem a sua regra: um `GET` numa rota de `BUSCAS` com `q` nos
// parâmetros reprova fora das exceções (use a função de lib/listas-apoio.ts). Não vê a rota montada em template (`/${rota}`).
// O que a guarda NÃO vê (cuidado ao confiar nela):
// - `queryOptions({ queryFn })` e `useQueries`: a consulta não é um `useQuery(` com o `GET` no mesmo argumento;
// - `queryFn` que chama um helper declarado em outro lugar (`queryFn: buscarLojas`): o `GET` fica longe do `useQuery(`;
// - `useQuery` de um `GET` montado com variável (`GET(rota)`) ou com a rota só no `queryKey`;
// - `useInfiniteQuery`/`useSuspenseQuery` entram, mas `useQuery` de outro nome (wrapper próprio) não entra.
// DUP-124: a rota de formas ou de centros como texto de tabela (`forma_id: "/formas-pagamento"`, `["/centros-custo", ...]`)
// também reprova fora de lib/listas-apoio.ts: quem monta o `GET` a partir da tabela cria cache próprio e pede o cadastro
// de novo. Use `QK_FORMAS`/`listarFormas` e `QK_CENTROS`/`listarCentros` com `queryClient.fetchQuery`.
// Uso: node scripts/check-listas-apoio.mjs
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const RAIZ = join(dirname(fileURLToPath(import.meta.url)), "..");
const PASTA = "apps/web/src";
/** Rota da API -> gancho que a serve. */
export const ROTAS = {
  "/funcionarios": "useFuncionarios({ ativos?, enabled? }) ou useFuncionariosOpcoes()",
  "/lojas": "useLojas()",
  "/centros-custo": "useCentros()",
  "/formas-pagamento": "useFormas()",
};
/** Rotas que não podem aparecer como texto solto numa tabela de rotas (DUP-124) -> o que usar no lugar. */
export const ROTAS_EM_TABELA = {
  "/formas-pagamento": "QK_FORMAS/listarFormas (ou useFormas())",
  "/centros-custo": "QK_CENTROS/listarCentros (ou useCentros())",
};
const EXCECOES = {
  "apps/web/src/lib/listas-apoio.ts": "o próprio gancho.",
};
/** Rota da API -> função de lib/listas-apoio.ts que faz a busca por `q` dos campos de busca (DUP-264). */
export const BUSCAS = {
  "/clientes": "buscarClientesCadastro(termo)",
  "/transportadoras": "buscarTransportadoras(termo)",
  "/fornecedores": "buscarFornecedores(termo)",
};
/** Quem busca de outro jeito, de propósito: vale só para as rotas de `BUSCAS`. */
const EXCECOES_BUSCA = {
  "apps/web/src/shell/CommandPalette.tsx": "paleta de comandos: 5 itens, com useQuery.",
  "apps/web/src/pages/campo/clientes-local.ts": "escolha de cliente do campo: só ativos, por vendedor, paginada.",
};
const CONSULTA = /\buse(?:Infinite|Suspense)?Query\s*(?:<[^>]*>)?\s*\(/g;
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\/]/g, "\\$&");

/** Fim (índice do `)` que fecha) do parêntese aberto em `ini`, pulando textos entre aspas. */
function fecha(codigo, ini) {
  let nivel = 0;
  for (let i = ini; i < codigo.length; i++) {
    const c = codigo[i];
    if (c === '"' || c === "'" || c === "`") {
      for (i++; i < codigo.length && codigo[i] !== c; i++) if (codigo[i] === "\\") i++;
    } else if (c === "(") nivel++;
    else if (c === ")" && --nivel === 0) return i;
  }
  return codigo.length;
}

/** Consultas com GET numa rota de `ROTAS` ([{ linha, rota }], linha 1-based do `useQuery`) e rotas de `ROTAS_EM_TABELA`
 * como texto de tabela ([{ linha, rota, tabela: true }], linha do texto); e buscas por `q` numa rota de `BUSCAS`
 * ([{ linha, rota, busca: true }], linha do `GET`). Comentário não conta. */
export function achar(fonte) {
  const codigo = tira(fonte);
  const achados = [];
  for (const m of codigo.matchAll(CONSULTA)) {
    const abre = m.index + m[0].length - 1;
    const corpo = codigo.slice(abre, fecha(codigo, abre) + 1);
    for (const rota of Object.keys(ROTAS)) {
      if (new RegExp(`\\bGET\\(\\s*["'\`]${esc(rota)}["'\`]`).test(corpo)) achados.push({ linha: codigo.slice(0, m.index).split("\n").length, rota });
    }
  }
  for (const rota of Object.keys(ROTAS_EM_TABELA)) {
    // valor de propriedade (`chave: "/rota"`) ou item de lista/tupla (`["/rota"`, `, "/rota"`); `GET("/rota")` não casa: tem `(` antes.
    for (const m of codigo.matchAll(new RegExp(`[:,\\[]\\s*["'\`]${esc(rota)}["'\`]`, "g"))) achados.push({ linha: codigo.slice(0, m.index).split("\n").length, rota, tabela: true });
  }
  for (const rota of Object.keys(BUSCAS)) {
    for (const m of codigo.matchAll(new RegExp(`\\bGET\\(\\s*["'\`]${esc(rota)}["'\`]`, "g"))) {
      const abre = m.index + m[0].indexOf("(");
      // `q:` ou o atalho `{ q, ... }`; `c.q` não é a chave do parâmetro.
      if (/(?<![\w$.])q\s*[:,}]/.test(codigo.slice(abre, fecha(codigo, abre) + 1))) achados.push({ linha: codigo.slice(0, m.index).split("\n").length, rota, busca: true });
    }
  }
  return achados;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const erros = [];
  for (const f of arquivosDe(join(RAIZ, PASTA), { excluir: /\.test\./ })) {
    const rel = relative(RAIZ, f).split("\\").join("/");
    if (rel in EXCECOES) continue;
    for (const { linha, rota, tabela, busca } of achar(readFileSync(f, "utf8"))) {
      if (busca && rel in EXCECOES_BUSCA) continue;
      const [oque, use] = busca ? [`busca em ${rota} escrita à mão`, BUSCAS[rota]]
        : tabela ? [`${rota} em tabela de rotas`, ROTAS_EM_TABELA[rota]]
        : [`useQuery em ${rota} copiado`, ROTAS[rota]];
      erros.push(`${rel}:${linha}: ${oque}; use ${use} de apps/web/src/lib/listas-apoio.ts`);
    }
  }
  if (erros.length) {
    console.error(erros.join("\n"));
    process.exit(1);
  }
  console.log(`check-listas-apoio: ok (${Object.keys(ROTAS).join(", ")} só pelos ganchos de lib/listas-apoio.ts; formas e centros nunca em tabela de rotas; busca de ${Object.keys(BUSCAS).join(", ")} só pelas funções de lá)`);
}
