#!/usr/bin/env node
// Guarda do ROB-59 e do QUAL-32: `.catch(() => undefined)`, `.catch(() => null)`, `.catch(() => {})`, `.catch(() => ({}))` e as variantes (com o parâmetro do
// erro, `void 0`, `[]`, `""`, `false`, `0`, bloco só com `return`, `.catch(noop)`, `.catch(function () {})`, `.then(undefined, () => {})`) em apps/web/src engolem a
// falha sem dizer nada. Quando a chamada é só enfeite (câmera, vibração, miniatura, pré-carga do menu), tudo bem, mas isso precisa estar
// escrito: `// melhor-esforço: <motivo>` na própria linha ou na de cima. Quando a falha muda o que a pessoa faz (o preço da linha, o
// aviso do cadastro do cliente, a condição de pagamento do fornecedor), o `.catch` avisa: `toast("<o que não veio>. <o que fazer>", "erro")`.
// - O comentário e o texto entre aspas não contam (o `tira` do varredor, com `semTextos`).
// - `.catch(() => { /* motivo */ })`: bloco com comentário dentro já diz o motivo e não conta.
// - QUAL-38: o `try { … } catch {}` / `catch (e) {}` / `catch { return null; }` (mesma lista de valores) é a mesma falha engolida e segue a mesma regra: o marcador na
//   linha, na de cima ou dentro do bloco libera; o `catch` que chama qualquer coisa (toast, console, reportar, set…) trata e não casa.
// - ROB-83: o `catch (e) { if (e instanceof ApiError) { … } }` sem nada depois do `if` também engole: erro que não é da API (rede caída, `TypeError`) não diz nada e o modal
//   fica aberto. Acrescente `else toast(msgErro(e, "Não foi possível salvar."), "erro")` (lib/erro.ts) ou o marcador `// melhor-esforço: <motivo>`.
// - Os que já existiam entram no teto por arquivo (scripts/check-catch-mudo.teto.json, arquivo -> { max, motivo }); só desce.
//   Ponto novo em arquivo fora do teto, ou acima dele, reprova: escreva o motivo ou trate a falha.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const TESTE = /\.test\.tsx?$/;
// Os valores que não dizem nada (QUAL-32): `undefined`, `null`, `void 0`, `[]`, `""`, `''`, ``` `` ```, `false`, `0`, `{}` e `({})`, com `as <tipo>` no fim
// (`[] as T[]`). Com `semTextos`, um texto com conteúdo vira aspas com espaços: só o texto vazio casa.
const VALOR = String.raw`(?:undefined|null|void\s+0|\[\s*\]|""|''|\x60\x60|false|0|\{\s*\}|\(\s*\{\s*\}\s*\))(?:\s+as\s+[\w.<>\[\]|&\s]+?)?`;
// Bloco que não faz nada: vazio ou só um `return` (com ou sem um dos valores acima). Bloco que chama alguma coisa (toast, setErro) trata a falha e não casa.
const BLOCO = String.raw`\{\s*(?:return(?:\s+${VALOR})?\s*;?\s*)?\}`;
// Parâmetro do erro: nenhum, `(e)`, `(_)`, `(e: unknown)` ou `e`.
const PARAM = String.raw`(?:\(\s*(?:\w+\s*(?::\s*[\w.<>\[\]|&\s]+?)?)?\s*\)|\w+)`;
// A função que engole: seta (com ou sem `async`) de valor ou de bloco mudo, `function () {}` e `noop`.
const FUNCAO = String.raw`(?:(?:async\s+)?${PARAM}\s*=>\s*(?:${VALOR}|${BLOCO})|function\s*\w*\s*\(\s*\w*\s*\)\s*${BLOCO}|noop)`;
// `.catch(FUNCAO)` e `.then(undefined, FUNCAO)` (ou `null`); com ou sem espaços e quebras de linha.
const MUDO = new RegExp(String.raw`\.(?:catch\(\s*${FUNCAO}\s*,?\s*\)|then\(\s*(?:undefined|null)\s*,\s*${FUNCAO}\s*,?\s*\))`, "g");
// `catch {}`, `catch (e) {}`, `catch (e: unknown) { return null; }` de `try`: o `catch` não vem depois de `.` (aí é o da promessa, tratado acima).
const TRY = new RegExp(String.raw`(?<![.\w$])catch\s*(?:\(\s*\w*\s*(?::\s*[\w.<>\[\]|&\s]+?)?\s*\)\s*)?${BLOCO}`, "g");
// `// melhor-esforço: motivo` ou, numa linha só, `/* melhor-esforço: motivo */` (o `*` logo depois dos dois pontos não é motivo).
const MARCADOR = /(?:\/\/|\/\*)\s*melhor-esforço\s*:\s*[^\s*]/;
const COMENTARIO = /\/\/|\/\*/;
// ROB-83: `catch (e) {` seguido de `if (e instanceof ApiError) {` (o `catch` de `try`, não o da promessa).
const SO_API = /(?<![.\w$])catch\s*\(\s*(\w+)\s*(?::\s*\w+\s*)?\)\s*\{\s*if\s*\(\s*\1\s+instanceof\s+ApiError\s*\)\s*\{/g;

/** Posição logo depois do `}` que fecha o `{` aberto em `i - 1` (o texto já vem sem comentários e sem o conteúdo das aspas). */
function depoisDoBloco(src, i) {
  for (let prof = 1; i < src.length; i++) {
    if (src[i] === "{") prof++;
    else if (src[i] === "}" && --prof === 0) return i + 1;
  }
  return src.length;
}

/** ROB-83: os `catch (e) { if (e instanceof ApiError) { … } }` em que o `if` é a última coisa do `catch` (nada trata o erro que não é da API): [{ index, texto }]. */
function soApiError(limpo) {
  const achados = [];
  for (const m of limpo.matchAll(SO_API)) {
    const fimIf = depoisDoBloco(limpo, m.index + m[0].length);
    if (/^\s*\}/.test(limpo.slice(fimIf))) achados.push({ index: m.index, texto: m[0] });
  }
  return achados;
}

/**
 * Os `.catch` e `try/catch` mudos de `fonte` sem `// melhor-esforço: <motivo>` na linha ou na de cima: [{ linha, trecho }] (1-based).
 * O marcador sem motivo (`// melhor-esforço` ou `// melhor-esforço:`) não vale.
 */
export function catchesMudos(fonte) {
  const bruto = fonte.split("\n");
  const limpo = tira(fonte, { semTextos: true });
  const achados = [];
  const casos = [...limpo.matchAll(MUDO), ...limpo.matchAll(TRY), ...soApiError(limpo).map((a) => ({ index: a.index, 0: a.texto }))].sort((a, b) => a.index - b.index);
  for (const m of casos) {
    const original = fonte.slice(m.index, m.index + m[0].length);
    if (COMENTARIO.test(original)) continue; // bloco com comentário dentro: o motivo está escrito
    const linha = limpo.slice(0, m.index).split("\n").length;
    if (MARCADOR.test(bruto[linha - 1] ?? "") || MARCADOR.test(bruto[linha - 2] ?? "")) continue;
    achados.push({ linha, trecho: original.replace(/\s+/g, " ") });
  }
  return achados;
}

/** Confere a pasta `raiz` do repositório; devolve { erros, avisos, total, porArquivo }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-catch-mudo.teto.json"))) {
  const base = join(raiz, SRC);
  const uso = {};
  for (const arq of arquivosDe(base, { excluir: TESTE })) {
    const rel = `${SRC}/${relative(base, arq).split("\\").join("/")}`;
    for (const c of catchesMudos(readFileSync(arq, "utf8"))) (uso[rel] ??= []).push(`${rel}:${c.linha} ${c.trecho}`);
  }
  const { erros, avisos } = compararComTeto(uso, teto, {
    acima: (arq, l, max) => `${arq}: ${l.length} .catch/catch mudo(s), o teto é ${max}. Se a falha muda o que a pessoa faz, avise com toast("<o que não veio>. <o que fazer>", "erro"); se é só enfeite, escreva «// melhor-esforço: <motivo>» na linha ou na de cima.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} .catch/catch mudo(s), o teto é ${max}; baixe o teto em scripts/check-catch-mudo.teto.json.`,
    sumiu: (arq) => `${arq}: nenhum .catch/catch mudo sem motivo; tire do teto em scripts/check-catch-mudo.teto.json.`,
  });
  return { erros, avisos, total: Object.values(uso).reduce((a, b) => a + b.length, 0), porArquivo: uso };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  if (process.argv.includes("--listar")) for (const [a, l] of Object.entries(r.porArquivo)) console.log(`${a} (${l.length}):\n  ${l.join("\n  ")}`);
  console.log(`check-catch-mudo: ok (${r.total} .catch/catch mudo(s) no teto, nenhum novo)`);
}
