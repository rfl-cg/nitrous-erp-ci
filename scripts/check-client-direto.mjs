#!/usr/bin/env node
// Guarda do ROB-91, invertida no QUAL-47: **toda** menção ao cliente openapi-fetch cru (`api.client`, `clientePublico`) precisa estar dentro de um invólucro conhecido.
// O openapi-fetch lê o corpo do 2xx como JSON e lança `SyntaxError` quando é HTML (portal de rede de hotel, proxy): quem passa por `api.call`,
// `api.callTruncada`, `api.callBlob`, `api.callResposta` (para ler cabeçalho) ou `chamarPublico` recebe `ServidorIndisponivel` («tente de novo»); o uso cru, não.
// Antes a guarda era uma regex em `await api.client.X`, que o `.then` sem `await`, o `return`, a chamada na linha de baixo e o apelido (`const c = api.client`) enganavam.
// Agora: acha cada `api.client`/`clientePublico` (fora de comentário e texto) e só deixa passar o que está no 1º argumento de um invólucro, o `import` e a definição do cliente público.
// Exceções de verdade ficam no teto de scripts/check-client-direto.teto.json: arquivo -> { max, motivo }. O teto só desce e hoje é vazio.
// Comentários e textos não contam (`tira`); testes (`.test.`) ficam de fora.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { argumentosDaChamada, arquivosDe, tira } from "./lib/varredor.mjs";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";

const PASTAS = ["apps/web/src"];
const CLIENTE = /\b(api\s*\.\s*client|clientePublico)\b/g;
/** Abertura da chamada de um invólucro: `api.call(`, `api.callTruncada<T>(`, `chamarPublico(`. */
const INVOLUCRO = /\b(?:api\s*\.\s*(?:call|callTruncada|callBlob|callResposta)|chamarPublico)\s*(?:<[^()]*>)?\s*\(/g;
/** `import … from "x"` e `export { … } from "x"` (em várias linhas; os textos já estão em branco, só as aspas ficam). */
const IMPORTACAO = /^[ \t]*(?:import|export)\b[^;"'`]*?\bfrom\s*(["'`])[ \t]*\1/gm;
/** `const { client } = api` / `const { client: c } = api`: o cliente cru sai do `api` sem o `api.client` que a guarda procura. */
const DESESTRUTURA = /\{[^{}]*\bclient\b[^{}]*\}\s*=\s*api\b(?!\s*[.\[])/g;
/** `api["client"]` (os textos já estão em branco, só as aspas ficam). */
const COLCHETES = /\bapi\s*\[\s*(["'`])\s*\1\s*\]/g;
/** A definição do cliente público (lib/publico.ts): o único lugar que o cria. */
const DEFINICAO = /^\s*=\s*criarClientePublico\s*\(/;

const DICA = {
  "api.client": "use api.call, api.callTruncada, api.callBlob ou api.callResposta (para ler cabeçalho)",
  clientePublico: "use chamarPublico",
};

/** Intervalos [ini, fim) dos primeiros argumentos de cada invólucro (o `argumentosDaChamada` balanceia `()`, `[]`, `{}`, textos e `${…}`). */
function argumentosDosInvolucros(t) {
  return [...t.matchAll(INVOLUCRO)].flatMap((m) => {
    const c = argumentosDaChamada(t, m.index + m[0].length - 1);
    return c?.args[0] ? [{ ini: c.args[0].ini, fim: c.args[0].fim }] : [];
  });
}

/**
 * Achados de cliente cru (fora de comentários e textos): [{ linha, trecho, quem, tipo, dica }].
 * - `tipo: "sem-involucro"`: `api.client.X(…)`/`clientePublico.X(…)` fora do 1º argumento de `api.call*`/`chamarPublico` (com ou sem `await`, em `.then`, `return`…).
 *   Um `api.call(ok ? api.client.GET(…) : api.client.GET(…))` ou `api.call(Promise.all([…]))` conta como dentro; uma função (`=>`) dentro do argumento, não.
 * - `tipo: "apelido"`: `api.client`/`clientePublico` sem `.método` (`const c = api.client`, `{ GET } = api.client`): o apelido escapa de qualquer invólucro.
 * - `const { client } = api` e `api["client"]` também são achados (o `api.client` não aparece escrito).
 * Ficam de fora: `import`/`export … from` e a definição `= criarClientePublico(`.
 */
export function analisar(fonte) {
  const t = tira(fonte, { semTextos: true });
  const orig = fonte.split("\n");
  const importacoes = [...t.matchAll(IMPORTACAO)].map((m) => [m.index, m.index + m[0].length]);
  const dentro = argumentosDosInvolucros(t);
  const achados = [];
  for (const m of t.matchAll(CLIENTE)) {
    const ini = m.index;
    const fim = ini + m[0].length;
    const quem = m[1].replace(/\s+/g, "");
    if (importacoes.some(([a, b]) => ini >= a && ini < b)) continue;
    if (quem === "clientePublico" && DEFINICAO.test(t.slice(fim, fim + 80))) continue;
    const metodo = /^\s*(?:\?\.|\.|\[)/.test(t.slice(fim, fim + 20));
    if (metodo && dentro.some((a) => ini >= a.ini && ini < a.fim && !/=>|\bfunction\b/.test(t.slice(a.ini, ini)))) continue;
    const linha = t.slice(0, ini).split("\n").length;
    achados.push({ linha, trecho: orig[linha - 1].trim().slice(0, 140), quem, tipo: metodo ? "sem-involucro" : "apelido", dica: metodo ? DICA[quem] : `não crie apelido de ${quem}: chame ${quem}.X(…) direto, dentro do invólucro` });
  }
  for (const m of t.matchAll(DESESTRUTURA)) {
    const linha = t.slice(0, m.index).split("\n").length;
    achados.push({ linha, trecho: orig[linha - 1].trim().slice(0, 140), quem: "api.client", tipo: "apelido", dica: "não tire o `client` do `api`: chame api.call(api.client.X(…)) direto, dentro do invólucro" });
  }
  for (const m of t.matchAll(COLCHETES)) {
    const linha = t.slice(0, m.index).split("\n").length;
    achados.push({ linha, trecho: orig[linha - 1].trim().slice(0, 140), quem: "api.client", tipo: "apelido", dica: DICA["api.client"] });
  }
  return achados.sort((a, b) => a.linha - b.linha);
}

/** Confere a pasta `raiz` do repositório; devolve { erros, avisos }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-client-direto.teto.json"))) {
  const uso = {};
  for (const pasta of PASTAS) {
    let lista;
    try { lista = [...arquivosDe(join(raiz, pasta), { excluir: /\.test\./ })]; } catch { continue; }
    for (const arq of lista) {
      const rel = relative(raiz, arq).split("\\").join("/");
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}  ← ${x.dica}`);
    }
  }
  return compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} uso(s) do cliente cru fora de um invólucro (um 2xx com HTML só vira «tente de novo» dentro dele).\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} uso(s) do cliente cru, o teto é ${max}.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-client-direto.teto.json.`,
    sumiu: (arq) => `${arq}: sem usos; tire do teto em scripts/check-client-direto.teto.json.`,
  });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const resultado = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(resultado)) process.exit(1);
  console.log("check-client-direto: ok (todo `api.client`/`clientePublico` está dentro de api.call*, callResposta ou chamarPublico)");
}
