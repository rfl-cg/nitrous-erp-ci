#!/usr/bin/env node
// Guarda do QUAL-43 (ROB-86): um manipulador `async` que faz `await api.…` (ou `.mutateAsync(`, `api.call(`) sem `try` e sem `.catch(` deixa a falha virar
// promessa rejeitada, sem aviso: a `MutationCache` só marca o estado da rede e não há `unhandledrejection`. A pessoa confirma «Revogar chave», a API recusa
// (409, 403, rede) e nada diz que a chave continua valendo. Em apps/web/src (sem `.test.`), reprova:
//   - (a lambda `() => api.call(…)` entregue a `run(`/`fazer(`/`agir(` não conta: quem a recebe já trata a falha)
//   - `const x = async (…) => {` e `onClick={async (…) => {` (corpo em bloco) cujo corpo tem `await api.`/`await apiEmpresa.`/`.mutateAsync(`
//     e NÃO tem `try`, `.catch(` nem a chamada de `rodar(`, `executar(` ou `avisarFalha(`.
// Conserto: `const excluir = avisarFalha(async (id) => {…}, "Não foi possível excluir.")` com `useAvisarFalha()` (ui/useAvisarFalha.ts), `useBaixarArquivo`
// para baixar arquivo, ou um `try/catch` que mostra `toast(msgErro(e, "…"), "erro")` (lib/erro.ts).
// - Comentário e conteúdo de texto entre aspas não contam (o `tira` do varredor, com `semTextos`).
// - Exceção: `// acao-sem-aviso:ok <motivo>` na linha do manipulador ou na de cima (sem motivo não vale).
// - Teto por arquivo em scripts/check-acao-sem-aviso.teto.json (arquivo -> { max, motivo }); só desce. Meta: zero.
// Limite: um `try`/`.catch(` em qualquer ponto do corpo (até o de um callback aninhado) já conta como tratamento, mesmo que o `await api.` fique fora dele; o `async` declarado com outra sintaxe (`function`, método de objeto, argumento solto) e o `await` de uma função local que chama a API passam sem ser vistos.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const TESTE = /\.test\.tsx?$/;
// O começo do manipulador: `const x = async` / `const x: T = async` / `onClick={async`; depois vêm os parâmetros, o tipo de retorno e `=> {`.
const INICIO = /(?:\bconst\s+\w+\s*(?::(?:=>|[^=\n])+?)?=(?!>)|\bonClick=\{)\s*async\s*(?=\()/g;
const CHAMA_API = /\bawait\s+api(?:Empresa)?\s*\.|\.mutateAsync\s*\(/;
const TRATA = /\btry\b|\.catch\s*\(|\b(?:rodar|executar|avisarFalha)\s*\(/;
const MARCADOR = /\/\/\s*acao-sem-aviso:ok\s+[^\s*]/;

/** Posição do fecho que casa com o abre em `i` (`(`/`{`); `-1` se não fecha. O texto já vem sem comentários e sem o conteúdo das aspas. */
function fecho(src, i) {
  const abre = src[i];
  const fecha = abre === "(" ? ")" : "}";
  for (let prof = 0; i < src.length; i++) {
    if (src[i] === abre) prof++;
    else if (src[i] === fecha && --prof === 0) return i;
  }
  return -1;
}

/**
 * Os manipuladores `async` de `fonte` que chamam a API sem tratar a falha e sem `// acao-sem-aviso:ok <motivo>` na linha ou na de cima:
 * [{ linha, trecho }] (1-based). O marcador sem motivo não vale.
 */
export function acoesSemAviso(fonte) {
  const bruto = fonte.split("\n");
  const limpo = tira(fonte, { semTextos: true });
  const achados = [];
  for (const m of limpo.matchAll(INICIO)) {
    const abreParam = m.index + m[0].length;
    const fechaParam = fecho(limpo, abreParam);
    if (fechaParam < 0) continue;
    const seta = /^\s*(?::[^=]*?)?=>\s*\{/.exec(limpo.slice(fechaParam + 1)); // `): Promise<T[]> => {`; corpo sem bloco (`=> expr`) fica de fora
    if (!seta) continue;
    const abreCorpo = fechaParam + 1 + seta[0].length - 1;
    const fimCorpo = fecho(limpo, abreCorpo);
    if (fimCorpo < 0) continue;
    const corpo = limpo.slice(abreCorpo, fimCorpo + 1);
    if (!CHAMA_API.test(corpo) || TRATA.test(corpo)) continue;
    const linha = limpo.slice(0, m.index).split("\n").length;
    if (MARCADOR.test(bruto[linha - 1] ?? "") || MARCADOR.test(bruto[linha - 2] ?? "")) continue;
    achados.push({ linha, trecho: (bruto[linha - 1] ?? "").trim().slice(0, 100) });
  }
  return achados;
}

/** Confere a pasta `raiz` do repositório; devolve { erros, avisos, total, porArquivo }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-acao-sem-aviso.teto.json"))) {
  const base = join(raiz, SRC);
  const uso = {};
  for (const arq of arquivosDe(base, { excluir: TESTE })) {
    const rel = `${SRC}/${relative(base, arq).split("\\").join("/")}`;
    for (const c of acoesSemAviso(readFileSync(arq, "utf8"))) (uso[rel] ??= []).push(`${rel}:${c.linha} ${c.trecho}`);
  }
  const { erros, avisos } = compararComTeto(uso, teto, {
    acima: (arq, l, max) => `${arq}: ${l.length} ação(ões) async que chama(m) a API sem try/.catch/avisarFalha, o teto é ${max}. Embrulhe com useAvisarFalha (ui/useAvisarFalha.ts), use useBaixarArquivo ou um try/catch com toast(msgErro(e, "…"), "erro"); «// acao-sem-aviso:ok <motivo>» libera um ponto.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} ação(ões) async sem aviso, o teto é ${max}; baixe o teto em scripts/check-acao-sem-aviso.teto.json.`,
    sumiu: (arq) => `${arq}: nenhuma ação async sem aviso; tire do teto em scripts/check-acao-sem-aviso.teto.json.`,
  });
  return { erros, avisos, total: Object.values(uso).reduce((a, b) => a + b.length, 0), porArquivo: uso };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  if (process.argv.includes("--listar")) for (const [a, l] of Object.entries(r.porArquivo)) console.log(`${a} (${l.length}):\n  ${l.join("\n  ")}`);
  console.log(`check-acao-sem-aviso: ok (${r.total} ação(ões) async sem aviso no teto, nenhuma nova)`);
}
