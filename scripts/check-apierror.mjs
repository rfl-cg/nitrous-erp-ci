#!/usr/bin/env node
// Guarda do ROB-10: ninguém monta `ApiError` à mão. Use `ApiError.daResposta(res, corpo?)` (resposta HTTP) ou `api.call`/`api.callBlob`.
// Exceções de verdade ficam no teto de scripts/check-apierror.teto.json: arquivo -> { max, motivo }. O teto só desce.
// O próprio api-client e o console (cliente separado, de propósito) ficam de fora.
// DUP-83: na web, o código de status do erro da API só é conferido em apps/web/src/lib/erro.ts (`ehStatus(e, ...codigos)`,
// `ehNaoEncontrado`, `statusDe`). Reprova `instanceof ApiError` seguido de `.status` na mesma linha (`&&`, `||` ou `?:`)
// fora de lib/erro.ts, com teto zero (sem arquivo de exceções). Objeto já tipado (`x.status` sem `instanceof`) não conta.
// DUP-85: reprova também o atalho `(e as { status?: number }).status`, que lê o status de qualquer erro sem passar por lib/erro.ts.
// DUP-106b: a tela não lê `problem.type` à mão (`.includes`/`.endsWith`/`=== "/problemas/…"`): usa `e.codigo` do ApiError.
// DUP-145: qualquer leitura de `problem.type` e o prefixo `/problemas/` fora de packages/api-client reprovam, na web e no console
// (teto zero): use `ehProblema(e, "<codigo>")`, `e.ehProblema("<codigo>")` ou `e.codigo`.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./lib/varredor.mjs";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";

const PASTAS = ["apps/web/src", "apps/console/src", "packages"];
const FORA = [/^packages\/api-client\//, /^apps\/console\/src\/api\.ts$/, /node_modules/];
const PADRAO = /\bnew\s+ApiError\s*\(/;
const PASTAS_STATUS = ["apps/web/src"];
const FORA_STATUS = [/^apps\/web\/src\/lib\/erro\.ts$/];
const ERRO_LOCAL = /\b([\w.]+)\s+instanceof\s+Error\s*\?\s*\1\.message\s*:/;
const PADRAO_STATUS = /\binstanceof\s+ApiError\b.*\.status\b|\bas\s*\{\s*status\b/;
// `problem.type` lido à mão nas telas: `problem?.type?.includes(…)`, `e.problem.type?.endsWith(…)`, `problem.type === "…"`.
const PASTAS_TIPO = ["apps/web/src", "apps/console/src"];
const PADRAO_TIPO = /\bproblem\??\.type\b|["'`]\/problemas\//;

/** Linhas (fora de comentários e textos) que casam com `padrao`: [{ linha, trecho }]. */
function linhasCom(fonte, padrao) {
  const linhas = tira(fonte).split("\n");
  const orig = fonte.split("\n");
  const achados = [];
  linhas.forEach((l, i) => { if (padrao.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) }); });
  return achados;
}

/** Linhas com `new ApiError(` (fora de comentários): [{ linha, trecho }]. */
export const analisar = (fonte) => linhasCom(fonte, PADRAO);

/** DUP-83/DUP-85: linhas que conferem o status à mão (`instanceof ApiError` … `.status` ou `as { status`): [{ linha, trecho }]. */
export const analisarStatus = (fonte) => linhasCom(fonte, PADRAO_STATUS);

/** DUP-106b/DUP-145: linhas que leem `problem.type` ou escrevem o prefixo `/problemas/` (use `ehProblema(e, "…")` ou `e.codigo`): [{ linha, trecho }]. */
export const analisarTipo = (fonte) => linhasCom(fonte, PADRAO_TIPO);

function varrer(raiz, pastas, fora, analise) {
  const uso = {};
  for (const pasta of pastas) {
    let lista;
    try { lista = [...arquivosDe(join(raiz, pasta), { excluir: /\.test\./ })]; } catch { continue; }
    for (const arq of lista) {
      const rel = relative(raiz, arq).split("\\").join("/");
      if (fora.some((f) => f.test(rel))) continue;
      const a = analise(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
    }
  }
  return uso;
}

/** Confere a pasta `raiz` do repositório; devolve { erros, avisos }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-apierror.teto.json"))) {
  const montado = compararComTeto(varrer(raiz, PASTAS, FORA, analisar), teto, {
    novo: (arq, l) => `${arq}: ${l.length} \`new ApiError(\` à mão. Use ApiError.daResposta(res, corpo?) ou api.call/api.callBlob.\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} uso(s), o teto é ${max}. Use ApiError.daResposta.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-apierror.teto.json.`,
    sumiu: (arq) => `${arq}: sem usos; tire do teto em scripts/check-apierror.teto.json.`,
  });
  const status = compararComTeto(varrer(raiz, PASTAS_STATUS, FORA_STATUS, analisarStatus), {}, {
    acima: (arq, l) => `${arq}: ${l.length} status de ApiError conferido(s) à mão. Use ehStatus(e, ...codigos), ehNaoEncontrado, ehSemPermissao ou statusDe de lib/erro.ts.\n  ${l.join("\n  ")}`,
    abaixo: () => "",
    sumiu: () => "",
  });
  const tipo = compararComTeto(varrer(raiz, PASTAS_TIPO, [], analisarTipo), {}, {
    acima: (arq, l) => `${arq}: ${l.length} leitura(s) de problem.type à mão. Use ehProblema(e, "<codigo>"), e.ehProblema("<codigo>") ou e.codigo.\n  ${l.join("\n  ")}`,
    abaixo: () => "",
    sumiu: () => "",
  });
  const locais = varrer(raiz, PASTAS_STATUS, FORA_STATUS, (fonte) => linhasCom(fonte, ERRO_LOCAL));
  const errosLocais = Object.values(locais).flat().map((linha) => "Use msgErroLocal de lib/erro.ts em " + linha);
  return { erros: [...errosLocais, ...montado.erros, ...status.erros, ...tipo.erros], avisos: montado.avisos };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const resultado = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(resultado)) process.exit(1);
  console.log("check-apierror: ok (nenhum ApiError montado à mão, status conferido fora de lib/erro.ts nem problem.type lido à mão)");
}
