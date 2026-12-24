#!/usr/bin/env node
// Guarda do QUAL-49 (contra o retorno do DUP-242): o reinício «ao trocar de chave» sai de `useReiniciarAoTrocar`
// (apps/web/src/lib/useReiniciarAoTrocar.ts). Reprova `useEffect(() => { setX(false); setY(""); }, [chave])` (e a forma curta
// `useEffect(() => setX(0), [chave])`, e a forma `useEffect(function () { … }, [chave])`, nomeada ou não; QUAL-50) em apps/web/src: efeito cujo corpo é SÓ chamadas `setX(<constante>)` e que tem lista de dependências
// (uma chave ou várias; o gancho aceita as duas). `setX<tipo>(0)` com argumento de tipo conta. Constante = `false`, `true`, `null`, `undefined`, `[]`, número, texto literal sem `${}` ou `vazio`.
// - Não conta: efeito sem dependência (`[]`, só na montagem), condicional (`if (x) setY(false)`: o gancho roda sempre, então não o substitui), `async`,
//   `set` com valor que muda (`setX(dados.x)`, `setX((v) => …)`), efeito que faz outra coisa além do `set`, e o próprio gancho.
// - Caso novo justificado: `// reinicio:ok <motivo>` na linha do `useEffect` ou na de cima (sem motivo não vale); comentário não conta.
// - Teto por arquivo em scripts/check-reinicio-manual.teto.json (arquivo -> { max, motivo }): efeito novo reprova, e o teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { argumentosDaChamada, arquivosDe, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const TESTE = /\.test\.tsx?$/;
const GANCHO = `${SRC}/lib/useReiniciarAoTrocar.ts`;
const MARCADOR = /\/\/\s*reinicio:ok\s+\S/;
const CONSTANTE = String.raw`(?:true|false|null|undefined|vazio|\[\s*\]|-?\d[\d_.]*|"[^"\\]*"|'[^'\\]*'|` + "`[^`$\\\\]*`" + String.raw`)`;
// Argumento de tipo do TypeScript (`setX<number>(0)`, `setX<string | null>(null)`, `setX<Foo[]>([])`): `<…>` com um nível de `<…>` aninhado
// (`Array<Foo>`) e a seta `=>` aceita dentro (`setX<() => void>(null)`).
const ARG_TIPO = String.raw`(?:<(?:=>|[^<>]|<[^<>]*>)*>)?`;
const SET_CONSTANTE = new RegExp(String.raw`^set[A-Z]\w*${ARG_TIPO}\(\s*${CONSTANTE}\s*\)$`);
const ABERTURA = /\buseEffect\(/g;

/** Só chamadas `setX(<constante>)`? O corpo vem com ou sem chaves; `;` separa as instruções. */
function soZera(corpo) {
  let c = corpo.trim();
  if (c.startsWith("{") && c.endsWith("}")) c = c.slice(1, -1);
  // `;` separa as instruções; sem `;` (estilo sem ponto e vírgula) ou com `;` dentro de um texto, vale a quebra de linha.
  const todas = (sep) => {
    const instrucoes = c.split(sep).map((s) => s.trim()).filter(Boolean);
    return instrucoes.length > 0 && instrucoes.every((s) => SET_CONSTANTE.test(s));
  };
  return todas(";") || todas("\n");
}

/**
 * Corpo do efeito sem parâmetro: `() => corpo` (com ou sem chaves) ou `function () { corpo }` / `function nome() { corpo }`.
 * `async () => …` e `async function …` ficam de fora (o React não aceita promessa de retorno; não é o formato do reinício).
 */
function corpoDoEfeito(efeito) {
  const seta = /^\(\s*\)\s*=>\s*([\s\S]*)$/.exec(efeito);
  if (seta) return seta[1];
  return /^function\s*[\w$]*\s*\(\s*\)\s*(\{[\s\S]*\})$/.exec(efeito)?.[1] ?? null;
}

/** Linhas (1-based) dos `useEffect(() => <só setX(constante)>, [chave…])` sem `// reinicio:ok <motivo>`. Uma por efeito. */
export function achar(fonte) {
  const t = tira(fonte);
  const bruto = fonte.split("\n");
  const linhas = [];
  for (const m of t.matchAll(ABERTURA)) {
    const ch = argumentosDaChamada(t, m.index + m[0].length - 1);
    if (!ch || ch.args.length !== 2) continue;
    const [efeito, deps] = ch.args.map((a) => a.texto.trim());
    const corpo = corpoDoEfeito(efeito);
    if (corpo === null || !/^\[\s*\S[\s\S]*\]$/.test(deps) || !soZera(corpo)) continue;
    const l = t.slice(0, m.index).split("\n").length;
    if (![l - 1, l].some((n) => MARCADOR.test(bruto[n - 1] ?? ""))) linhas.push(l);
  }
  return linhas;
}

/** Confere a raiz do repositório; devolve { erros, avisos, total, porArquivo }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-reinicio-manual.teto.json"))) {
  const base = join(raiz, SRC);
  const uso = {};
  for (const arq of arquivosDe(base, { excluir: TESTE })) {
    const rel = `${SRC}/${relative(base, arq).split("\\").join("/")}`;
    if (rel === GANCHO) continue;
    for (const l of achar(readFileSync(arq, "utf8"))) (uso[rel] ??= []).push(`${rel}:${l}`);
  }
  const { erros, avisos } = compararComTeto(uso, teto, {
    acima: (arq, l, max) => `${arq}: ${l.length} efeito(s) que só zera(m) estado ao trocar de chave, o teto é ${max}. Use \`useReiniciarAoTrocar(chave, () => { setX(…); })\` (lib/useReiniciarAoTrocar.ts), ou escreva \`// reinicio:ok <motivo>\`.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} efeito(s) de reinício à mão, o teto é ${max}; baixe o teto em scripts/check-reinicio-manual.teto.json.`,
    sumiu: (arq) => `${arq}: nenhum efeito de reinício à mão; tire do teto em scripts/check-reinicio-manual.teto.json.`,
  });
  return { erros, avisos, total: Object.values(uso).reduce((a, b) => a + b.length, 0), porArquivo: uso };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  console.log(`check-reinicio-manual: ok (${r.total} efeito(s) de reinício à mão no teto, nenhum novo)`);
}
