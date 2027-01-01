#!/usr/bin/env node
// Guarda do DUP-17: data, hora e número que as telas mostram saem dos helpers de apps/web/src/lib
// (`datas.ts`: fmtData, fmtDataHora, fmtDiaISO, haTempo, dataLocal, somaDias…; `numeros.ts`: numeroCasas, numeroAte…; `format.ts`: brl, dataBR…).
// DUP-73b: primeira letra maiúscula escrita à mão (`x[0].toUpperCase() + x.slice(1)`, `charAt(0).toUpperCase()`,
// `.replace(/^./, (c) => c.toUpperCase())`) também sai: use `capitalizar` (lib/datas.ts).
// Reprova `toLocaleDateString/TimeString/String(...)`, `new Intl.NumberFormat(...)` e `new Intl.DateTimeFormat(...)`
// escritos à mão em apps/web/src, fora desses três arquivos e dos testes. Formato realmente novo: acrescente um helper
// (com parâmetros) em lib/datas.ts ou lib/numeros.ts. Caso especial de verdade entra em scripts/check-formatadores.teto.json
// (arquivo -> { max, motivo}); o teto só desce. `toLocaleLowerCase/UpperCase` (texto, não formato) não conta.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

// QUAL-15: o console (apps/console) também passa pela guarda; a formatação dele sai de apps/console/src/format.ts.
const PASTAS = ["apps/web/src", "apps/console/src"];
const HELPERS = ["apps/web/src/lib/datas.ts", "apps/web/src/lib/numeros.ts", "apps/web/src/lib/format.ts", "apps/web/src/lib/csv.ts", "apps/console/src/format.ts"];
// DUP-43: `.toFixed(n).replace(...)` (vírgula à mão) é o mesmo defeito: use numeroPlano/usdDeMicro/tamanhoArquivo/distanciaCurta.
// DUP-42: conta de calendário à mão (`getFullYear()}-${String(` e `toISOString().slice(0, 10)`, que é UTC e vira o dia
// depois das 21h em Brasília) também sai de lib/datas.ts (dataLocal, somaDias, somaMesesISO, mesAnterior, listaMeses).
// DUP-69: data pura «AAAA-MM-DD» virada em «dd/mm/aaaa» (ou «dd/mm») por `split("-")…reverse()…join("/")` sai de
// fmtDiaISO/dataCurta; o «há 5 min» (a conta `(Date.now() - new Date(x).getTime()) / 60000` e o texto `há ${n} min|h`)
// sai de haTempo. Também reprova o «dd/mm» montado com slice (`${x.slice(8, 10)}/${x.slice(5, 7)}`, em template ou
// em JSX) e a data desmontada em texto (`const [a, m, d] = iso.split("-");` sem `.map(Number)`, para remontar invertida).
// ROB-29: célula de CSV escrita à mão (aspas dobradas com `.replace(…, '""')`/`.replaceAll('"', '""')`) sai de
// lib/csv.ts (celulaCsv, montarCsv, salvarCsv, blobCsv), que também neutraliza a fórmula (= + - @ no começo).
// DUP-119: lista literal (`[...]`, numa linha ou em várias) com os 7 dias da semana («dom»/«domingo»/«segunda-feira»…,
// com ou sem maiúscula) ou com os 12 meses («jan»/«janeiro»…) sai de lib/datas.ts (NOMES_DIA_SEMANA(_CURTO), comFeira,
// ORDEM_ISO, NOMES_MES(_CURTO), capitalizar, mesAno). Sem teto: nenhuma tela entra.
// QUAL-29: o corte dos 7 dias deixava passar a tabela copiada sem um deles. Agora reprova, sem teto: (a) 3 ou mais dias diferentes no mesmo array
// («Seg», «Ter», «Qua», com ou sem ponto, abreviados ou por extenso); (b) 3 ou mais separados por vírgula num literal só («Seg, Ter, Qua»);
// (c) abreviação com ponto («sáb.», «seg.») ou nome de terça a domingo (e «segunda-feira») sozinho num literal. Passam: «seg» sem ponto (classe CSS),
// «segunda» sozinha (ordinal), dois dias soltos, prosa («aos sábados») e comentário. A mensagem aponta NOMES_DIA_SEMANA e NOMES_DIA_SEMANA_CURTO.
// DUP-74: vírgula decimal à mão (`.replace(".", ",")` sobre texto ou `String(n)`) sai de `virgula` em lib/numeros.ts,
// que troca o primeiro ponto como o `br.Virgula` do Go (com `.toFixed(n)` antes, use numeroPlano).
// QUAL-12: a mesma conta com regex (`.replace(/\./, ",")`, `/\./g`, `/[.]/g`) e com `replaceAll(".", ",")` também sai de `virgula`.
// A troca de milhar (`.replace(/\./g, "")`, segundo argumento vazio) não é vírgula e passa.
// DUP-87: arredondamento à mão (`Math.round(x * 100) / 100`, `* 1000) / 1000`, `* 10000) / 10000`) sai de `arred(n, casas)`
// e reais para centavos (`Math.round(x * 100)`) de `paraCentavos`, os dois em @nitrous/numeros (reexportados por lib/numeros.ts).
// DUP-171: o tamanho de arquivo na conta à mão (`(bytes / 1024).toFixed(…)` e `(bytes / (1 << 20)).toFixed(…)`, que mostra «0 KB»
// e «12288 KB») sai de `tamanhoArquivo`/`kbArquivo` (lib/numeros.ts). Sem teto: nenhuma tela entra. Coordenada e caminho de SVG
// (`.toFixed` sem a divisão por 1024 ou 1 << 20 logo antes) não casam.
// Percentual, barra de progresso e zoom (`Math.round(p * 100)`, que não é dinheiro) ficam com o marcador
// `guarda-arred: <motivo>` num comentário na mesma linha (dentro de texto não vale).
// DUP-168: a moldura «se tem data, formata; senão traço» (`iso ? fmtHora(iso) : "—"`, com ou sem fuso, com «—» ou "" no vazio)
// sai de dataBR/dataHoraBR/horaBR/diaHoraBR (lib/format.ts), que levam `{ tz, vazio }`. Sem teto: nenhuma tela entra.
const PADRAO = new RegExp(
  [
    // DUP-171: `/ 1024).toFixed(` e `/ (1 << 20)).toFixed(`
    /\/\s*(?:1024|\(\s*1\s*<<\s*20\s*\))\s*\)\s*\.toFixed\(/.source,
    /\.toLocale(?:Date|Time)?String\(|\bIntl\.(?:NumberFormat|DateTimeFormat)\b|\.toFixed\([^()]*\)\.replace\(/.source,
    /getFullYear\(\)\}-\$\{\w+\(|toISOString\(\)\.(?:slice|substring)\(0, ?10\)/.source,
    /\.split\(["'`]-["'`]\)(?:\.slice\([^()]*\))?\.reverse\(\)(?:\.slice\([^()]*\))?\.join\(["'`]\/["'`]\)/.source,
    /\.slice\(8(?:, ?10)?\)\}\/\$?\{[\w.?\[\]]+\.slice\(5, ?7\)|\[\s*\w*\s*,\s*\w+\s*(?:,\s*\w+\s*)?\]\s*=\s*[\w.?]+(?:\.slice\(0, ?10\))?\.split\(["'`]-["'`]\)\s*;/.source,
    // QUAL-15: a mesma data por concatenação (`x.slice(8, 10) + "/" + x.slice(5, 7)`, como no console)
    /\.slice\(8(?:, ?10)?\)\s*\+\s*(?:"\/"|'\/'|`\/`)\s*\+\s*[\w.?\[\]]+\.slice\(5, ?7\)/.source,
    /\.replace(?:All)?\([^()]*,\s*(?:'""'|"\\"\\""|`""`)\s*\)/.source,
    /\[0\]\??\.toUpperCase\(\)\s*(?:\+|\}\$\{)|charAt\(0\)\.toUpperCase\(\)/.source,
    /(?:Date\.now\(\)|\.getTime\(\))\s*-\s*(?:new Date\([^()]*\)|\w+)\.getTime\(\)\)\s*\/\s*60_?000\b|há \$\{[^{}]*\} (?:min|h)\b/.source,
    /\?\s*fmt(?:Hora|DiaHora|DataHora|Data)\([^()]*\)\s*:\s*(?:"[^"]*"|'[^']*'|`[^`]*`)/.source,
  ].join("|"),
);

// DUP-119: nome (sem acento, minúsculo) -> índice do dia ou do mês. Aceita o nome inteiro, o abreviado e o «-feira».
const semAcento = (s) => s.normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase();
const DIAS = ["domingo", "segunda", "terca", "quarta", "quinta", "sexta", "sabado"];
const MESES = ["janeiro", "fevereiro", "marco", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"];
const indice = (nomes, feira) => new Map(nomes.flatMap((n, i) => [[n, i], [n.slice(0, 3), i], ...(feira && i % 6 ? [[`${n}-feira`, i]] : [])]));
const DIA = indice(DIAS, true);
const MES = indice(MESES, false);

const DICA_DIAS = "dias da semana saem de NOMES_DIA_SEMANA / NOMES_DIA_SEMANA_CURTO (lib/datas.ts); com ponto ou «-feira», use capitalizar/comFeira";
const DICA_MESES = "meses saem de NOMES_MES / NOMES_MES_CURTO (lib/datas.ts)";
// O literal inteiro, de qualquer tamanho (vazio e longo também): pular um deles troca o par das aspas e esconde o dia que vem depois na linha.
const LITERAL = /(["'`])((?:\\.|(?!\1)[^\\\n])*)\1/g;
// QUAL-29: abreviação do dia com ponto («sáb.», «seg.») e o nome por extenso de terça a domingo («terça», «quarta-feira», «domingo»), sozinhos num literal.
// «segunda» sozinha não entra (é também o ordinal) e a abreviação sem ponto não entra («seg» é a classe CSS do botão segmentado); «segunda-feira» entra.
const DIA_ABREVIADO_COM_PONTO = /^(?:seg|ter|qua|qui|sex|sab|dom)\.$/;
const DIA_POR_EXTENSO = /^(?:(?:terca|quarta|quinta|sexta)(?:-feira)?|segunda-feira|sabado|domingo)$/;
const diaDe = (texto) => DIA.get(semAcento(texto.trim()).replace(/\.$/, ""));

/** Índices (no texto sem comentários) das listas literais com os 7 dias da semana ou os 12 meses (DUP-119), e dos dias soltos (QUAL-29): [{ pos, dica }]. */
function listasDeNomes(codigo) {
  const achados = [];
  const listados = []; // arrays já apontados: os literais de dentro não viram achado de novo (uma lista = um achado, na linha do «[»)
  for (const m of codigo.matchAll(/\[[^[\]]*\]/g)) {
    const textos = [...m[0].matchAll(LITERAL)].map((t) => semAcento(t[2].trim()));
    const dias = new Set(textos.filter((t) => DIA.has(t.replace(/\.$/, ""))).map((t) => DIA.get(t.replace(/\.$/, ""))));
    const meses = new Set(textos.filter((t) => MES.has(t)).map((t) => MES.get(t)));
    // QUAL-29: 3 dias diferentes no mesmo array já é a tabela copiada (a lista dos 7 era o único corte).
    if (dias.size >= 3) achados.push({ pos: m.index, dica: DICA_DIAS });
    else if (meses.size === 12) achados.push({ pos: m.index, dica: DICA_MESES });
    if (dias.size >= 3) listados.push([m.index, m.index + m[0].length]);
  }
  for (const m of codigo.matchAll(LITERAL)) {
    if (listados.some(([ini, fim]) => m.index > ini && m.index < fim)) continue;
    const texto = semAcento(m[2].trim());
    // «Seg, Ter, Qua» num literal só: 3 ou mais itens separados por vírgula, todos dias.
    const itens = texto.split(/\s*,\s*/);
    const triplo = itens.length >= 3 && itens.every((i) => diaDe(i) !== undefined) && new Set(itens.map(diaDe)).size >= 3;
    if (triplo || DIA_ABREVIADO_COM_PONTO.test(texto) || DIA_POR_EXTENSO.test(texto)) achados.push({ pos: m.index, dica: DICA_DIAS });
  }
  return achados;
}

const MARCADOR_ARRED = /guarda-arred:\s*\S/;
// QUAL-12: vírgula decimal com texto ou com regex. Lê o código com o literal de regex mantido (`manterRegex`).
const PADRAO_VIRGULA =
  /\.replace(?:All)?\(\s*(?:\/\\\.\/[dgimsuvy]*|\/\[\.\]\/[dgimsuvy]*|"\."|'\.'|`\.`)\s*,\s*(?:","|','|`,`)\s*\)/;

/** Linha (base 0) → quantos `Math.round(… * 10^n) / 10^n` ou `Math.round(… * 100)` há nela (já sem comentários). */
function linhasDeArredondamento(codigo) {
  const achadas = new Map();
  const abre = /\bMath\.round\(/g;
  for (let m; (m = abre.exec(codigo)); ) {
    let fim = m.index + m[0].length;
    for (let prof = 1; fim < codigo.length && prof; fim++) {
      if (codigo[fim] === "(") prof++;
      else if (codigo[fim] === ")") prof--;
    }
    const dentro = codigo.slice(m.index + m[0].length, fim - 1);
    const fator = /\*\s*(100|1000|10000|1e[234])\s*,?\s*$/.exec(dentro)?.[1];
    if (!fator) continue;
    const divide = /^\s*\/\s*(100|1000|10000|1e[234])\b/.test(codigo.slice(fim));
    if (divide || fator === "100") {
      const linha = codigo.slice(0, m.index).split("\n").length - 1;
      achadas.set(linha, (achadas.get(linha) ?? 0) + 1);
    }
  }
  return achadas;
}

// DUP-73b: `tira` apaga literais de expressão regular, então `.replace(/^./, …)` é lido na linha crua (sem comentário).
const PADRAO_CRU = /\.replace\(\/\^\.\/,\s*\(?\w+\)?\s*=>\s*\w+\.toUpperCase\(\)\)/;

/** Linhas com formatação escrita à mão: [{ linha, trecho }]. */
export function analisar(fonte) {
  const linhas = fonte.split("\n");
  const codigo = tira(fonte);
  const comRegex = tira(fonte, { manterRegex: true }).split("\n");
  const arred = linhasDeArredondamento(codigo);
  const marcadas = new Set(
    codigo.split("\n").flatMap((l, i) => {
      // QUAL-14: o marcador (no comentário, não no texto) libera UM arredondamento da linha; o resto reprova.
      const liberado = MARCADOR_ARRED.test(linhas[i]) && !MARCADOR_ARRED.test(l) ? 1 : 0;
      const arredNaoLiberados = (arred.get(i) ?? 0) - liberado > 0;
      const crua = linhas[i];
      const cruaProibida = PADRAO_CRU.test(crua) && !/^\s*(\/\/|\*)/.test(crua);
      return PADRAO.test(l) || PADRAO_VIRGULA.test(comRegex[i]) || arredNaoLiberados || cruaProibida ? [i] : [];
    }),
  );
  const dicas = new Map();
  for (const { pos, dica } of listasDeNomes(codigo)) {
    const i = codigo.slice(0, pos).split("\n").length - 1;
    marcadas.add(i);
    dicas.set(i, dica);
  }
  return [...marcadas].sort((a, b) => a - b).map((i) => ({ linha: i + 1, trecho: linhas[i].trim().slice(0, 140), ...(dicas.has(i) && { dica: dicas.get(i) }) }));
}

/** Confere a pasta `raiz` do repositório contra o teto; devolve { erros, avisos, total }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-formatadores.teto.json"))) {
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta), { excluir: /\.test\.tsx?$/ })) {
      const rel = relative(raiz, arq).split("\\").join("/");
      if (HELPERS.includes(rel)) continue;
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}${x.dica ? `\n    → ${x.dica}` : ""}`);
    }
  }
  const r = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} formatação(ões) escrita(s) à mão. Use lib/datas.ts, lib/numeros.ts (arred, paraCentavos…) ou lib/format.ts (ou acrescente um helper com parâmetros); caso especial só entra no teto com motivo.\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} formatação(ões), o teto é ${max}. Use os helpers de lib/.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-formatadores.teto.json.`,
    sumiu: (arq) => `${arq}: sem formatação à mão; tire do teto em scripts/check-formatadores.teto.json.`,
  });
  return { ...r, total: Object.values(uso).reduce((a, b) => a + b.length, 0) };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  console.log(`check-formatadores: ok (${r.total} caso(s) no teto)`);
}
