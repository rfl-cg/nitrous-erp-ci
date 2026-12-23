#!/usr/bin/env node
// Guarda do QUAL-58: spec E2E não passa a depender do dia em que roda. O `mobile-fiscal-atividade-item` montava uma nota com a data
// de «hoje» e quebrou o lote quando o calendário passou de 14/12/2026 (a regra fiscal muda nessa data). Acusa em e2e/tests/**/*.ts:
//   - `new Date()` sem argumento (e `Date()` solto) e `Date.now()`;
//   - os «hojes» dos testes: `hoje()` e qualquer `hojeXxx()`, `diaDoMes()`, `competenciaAtual()`, `fimDoMes()` (e os apelidos do
//     import, como `hoje as dia`) e a constante `hojeISO` de helpers/nfe-xml.
// Não acusa o `Date.now()` que é só sufixo único: `Date.now().toString(36)`, `String(Date.now()).slice(-8)` e `${Date.now()}`.
// Nem o cronômetro ou prazo de espera, que mede duração e não monta data: `const t = Date.now()` (ou `+ prazo`) comparado depois
// com o próprio relógio (`Date.now() - t`, `fim - Date.now()`, `Date.now() < fim`), sem o nome entrar em `new Date(…)`.
// Também não acusa a definição dos auxiliares (e2e/tests/datas.ts) nem o arquivo que fixa o relógio do navegador
// (`page.clock.setFixedTime`, `setSystemTime` ou `install({ time })`; `install()` sem hora parte do relógio real e não conta, nem a
// hora fixada que vem da data real, como `setFixedTime(new Date())`).
// Uso relativo de propósito (ex.: «vence amanhã» no preparo e na asserção, da mesma base): `// data-real: <motivo>` na linha ou
// sozinho na linha de cima; para o arquivo todo, `// data-real-arquivo: <motivo>`. Sem motivo, o marcador não vale.
// Teto por arquivo, que só desce, em scripts/check-e2e-data.teto.json (arquivo -> { max, motivo }). Como escrever spec sem depender
// da data: docs/ARQUITETURA.md, «E2E: specs que não dependem do dia de hoje».
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { argumentosDaChamada, arquivosDe, tira } from "./lib/varredor.mjs";

const RAIZ = join(dirname(fileURLToPath(import.meta.url)), "..");
const PASTA = "e2e/tests";
// Onde `hoje()` e companhia são definidos: o uso é contado em quem chama.
const DEFINICOES = ["e2e/tests/datas.ts"];

const DE_DATAS = ["hoje", "diaDoMes", "competenciaAtual", "fimDoMes"]; // de ./datas; os `hojeXxx` valem de qualquer origem
const RELOGIO = /\bclock\s*\.\s*(setFixedTime|setSystemTime|install)\s*\(/g;
const MARCA = /\/\/\s*data-real:(.*)$/;
const MARCA_ARQUIVO = /\/\/\s*data-real-arquivo:(.*)$/;

/** `Date.now()` em `ini..fim` que só serve de sufixo único (não vira data). */
function sufixoUnico(codigo, ini, fim) {
  const antes = codigo.slice(Math.max(0, ini - 12), ini);
  const depois = codigo.slice(fim, fim + 24);
  if (/^\s*\.\s*toString\s*\(\s*(?:36)?\s*\)/.test(depois)) return true;
  if (/\bString\s*\(\s*$/.test(antes) && /^\s*\)\s*\.\s*slice\s*\(\s*-/.test(depois)) return true;
  return antes.endsWith("${") && depois.startsWith("}");
}

/** Posições dos `Date.now()` que só marcam início ou prazo de uma medida de duração (cronômetro, espera com limite). */
function cronometros(corpo) {
  const agora = String.raw`Date\s*\.\s*now\s*\(\s*\)`;
  const posicoes = new Set();
  const inicios = [...corpo.matchAll(new RegExp(String.raw`(?<![.\w$])([A-Za-z_$][\w$]*)\s*=\s*(${agora})`, "g"))];
  for (const nome of new Set(inicios.map((m) => m[1]))) {
    const n = String.raw`(?<![.\w$])${nome.replaceAll("$", "\\$")}(?![\w$.(\[])`;
    const medidas = [...corpo.matchAll(new RegExp(String.raw`${agora}\s*(?:-|[<>]=?)\s*${n}|${n}\s*(?:-|[<>]=?)\s*${agora}`, "g"))];
    if (!medidas.length || new RegExp(String.raw`\bnew\s+Date\s*\([^;\n]*${n}`).test(corpo)) continue;
    for (const m of inicios) if (m[1] === nome) posicoes.add(m.index + m[0].indexOf("Date"));
    for (const m of medidas) posicoes.add(m.index + m[0].indexOf("Date"));
  }
  return posicoes;
}

/** O arquivo fixa o relógio do navegador numa hora que não vem da data real (`usos`: as posições dela)? */
function relogioFixado(codigo, usos) {
  return [...codigo.matchAll(RELOGIO)].some((m) => {
    const abre = m.index + m[0].length - 1;
    const chamada = argumentosDaChamada(codigo, abre);
    if (!chamada?.args.length || (m[1] === "install" && !/\btime\b/.test(chamada.args[0].texto))) return false;
    return !usos.some((p) => p > abre && p < chamada.fim);
  });
}

/** Nomes que, neste arquivo, valem como «hoje»: { chamadas, constantes } (com os apelidos do import). */
function nomesImportados(codigo) {
  const chamadas = new Set(DE_DATAS);
  const constantes = new Set();
  for (const m of codigo.matchAll(/\bimport\s*\{([^}]*)\}\s*from\s*["']([^"']+)["']/g)) {
    for (const item of m[1].split(",")) {
      const [nome, apelido = nome] = item.trim().split(/\s+as\s+/);
      if (DE_DATAS.includes(nome) && /(?:^|\/)datas$/.test(m[2])) chamadas.add(apelido);
      if (nome === "hojeISO" && /(?:^|\/)nfe-xml$/.test(m[2])) constantes.add(apelido);
    }
  }
  return { chamadas, constantes };
}

/**
 * Usos da data real na fonte: `{ usos: [{ linha, trecho }], semMotivo: [linha] }`. Comentário, texto entre aspas e import não contam;
 * o `${…}` de um template conta. `definidoNoArquivo` marca a definição de um auxiliar (`function hojeX(`), que não é uso.
 */
export function analisar(fonte) {
  const linhas = fonte.split("\n");
  const semComentarios = tira(fonte);
  const semMotivo = [];
  let arquivoLiberado = false;
  const liberadas = new Set();
  linhas.forEach((l, i) => {
    const arquivo = l.match(MARCA_ARQUIVO);
    const linha = l.match(MARCA);
    const m = arquivo ?? linha;
    if (!m) return;
    if (!m[1].trim()) semMotivo.push(i + 1);
    else if (arquivo) arquivoLiberado = true;
    else {
      liberadas.add(i + 1);
      if (l.trim().startsWith("//")) liberadas.add(i + 2); // sozinho na linha: vale para a de baixo
    }
  });
  // O conteúdo dos textos some (mesmas posições); o `${…}` dos templates fica, porque `${Date.now()}` é código.
  const codigo = tira(fonte, { semTextos: true, manterInterpolacao: true });
  if (arquivoLiberado) return { usos: [], semMotivo };

  const { chamadas, constantes } = nomesImportados(semComentarios);
  // Os imports somem daqui para o nome importado não contar como uso.
  const corpo = codigo.replace(/\bimport\s*(?:type\s*)?\{[^}]*\}\s*from[^\n;]*/g, (m) => m.replace(/[^\n]/g, " "));
  const posicoes = [];
  for (const m of corpo.matchAll(/(?<![.\w$])(?:new\s+)?Date\s*\(\s*\)/g)) posicoes.push(m.index);
  const medidas = cronometros(corpo);
  for (const m of corpo.matchAll(/(?<![.\w$])Date\s*\.\s*now\s*\(\s*\)/g)) {
    if (!medidas.has(m.index) && !sufixoUnico(corpo, m.index, m.index + m[0].length)) posicoes.push(m.index);
  }
  for (const m of corpo.matchAll(/(?<![.\w$])([A-Za-z_$][\w$]*)\s*\(/g)) {
    if (!chamadas.has(m[1]) && !/^hoje[A-Z0-9_]\w*$/.test(m[1])) continue;
    if (!/\bfunction\s+$/.test(corpo.slice(Math.max(0, m.index - 12), m.index))) posicoes.push(m.index);
  }
  for (const nome of constantes) {
    for (const m of corpo.matchAll(new RegExp(`(?<![.\\w$])${nome.replaceAll("$", "\\$")}(?![\\w$])`, "g"))) posicoes.push(m.index);
  }
  if (relogioFixado(corpo, posicoes)) return { usos: [], semMotivo };
  // `export const hojeISO = …` em helpers/nfe-xml: o `new Date(Date.now() …)` dele já conta; a declaração não.
  const usos = posicoes
    .sort((a, b) => a - b)
    .map((p) => corpo.slice(0, p).split("\n").length)
    .filter((n) => !liberadas.has(n))
    .map((n) => ({ linha: n, trecho: linhas[n - 1].trim().slice(0, 120) }));
  return { usos, semMotivo };
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const teto = lerTeto(join(RAIZ, "scripts", "check-e2e-data.teto.json"));
  const uso = {};
  const erros = [];
  for (const f of arquivosDe(join(RAIZ, PASTA))) {
    const rel = relative(RAIZ, f).replaceAll("\\", "/");
    if (DEFINICOES.includes(rel)) continue;
    const { usos, semMotivo } = analisar(readFileSync(f, "utf8"));
    if (usos.length) uso[rel] = usos.map((u) => `${rel}:${u.linha}: ${u.trecho}`);
    for (const n of semMotivo) erros.push(`${rel}:${n}: marcador data-real sem motivo.`);
  }
  const como = "Use data fixa ou page.clock.setFixedTime (docs/ARQUITETURA.md, «E2E: specs que não dependem do dia de hoje»); se o uso é relativo de propósito, `// data-real: <motivo>`.";
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} uso(s) da data de hoje. ${como}\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} uso(s) da data de hoje, o teto é ${max}. ${como}\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-e2e-data.teto.json.`,
    sumiu: (arq) => `${arq}: sem uso da data de hoje; tire do teto em scripts/check-e2e-data.teto.json.`,
  });
  for (const [arq, t] of Object.entries(teto)) if (!t.motivo?.trim()) resultado.erros.push(`${arq}: teto sem motivo em scripts/check-e2e-data.teto.json.`);
  resultado.erros.push(...erros);
  if (imprimir(resultado)) process.exit(1);
  const total = Object.values(uso).reduce((a, b) => a + b.length, 0);
  console.log(`check-e2e-data: ok (${total} uso(s) da data de hoje em ${Object.keys(uso).length} arquivo(s), todos no teto)`);
}
