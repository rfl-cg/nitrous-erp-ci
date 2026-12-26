// Guarda de «em breve» e de botão sem ação (QUAL-01).
// Varre apps/web/src atrás de «em breve» (sem diferenciar maiúsculas nem acentos), `toast("Em breve…")` e
// manipulador vazio (`onClick={() => {}}`, `=> undefined`, `noop`, mesmo em várias linhas), chamada do helper `emBreve(`,
// `emBreve: true` em modules.ts e botão desabilitado com «breve» no title. Cada uso novo precisa de linha
// própria em apps/web/em-breve.txt, no formato
//   arquivo | trecho | item do BACKLOG, CHECKLIST ou FILA-PRONTA que resolve
// Falha (saída 1) com ocorrência fora da lista; avisa (sem falhar) entrada da lista que não existe mais.
// Uso: node scripts/em-breve.mjs   (da raiz do repositório)
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";

export const raizWeb = "apps/web/src";
export const arquivoLista = "apps/web/em-breve.txt";

export const normaliza = (s) => s.normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase().replace(/\s+/g, " ").trim();

const reToast = /toast\(\s*["'`]em breve/;
const reTexto = /em breve/;
const reHelper = /(?<!function )\bembreve\s*\(|toast\(.*chega (com o|na etapa)/; // helper emBreve(...) e «chega com o…» em toast
const reFlag = /\bembreve:\s*true\b/; // módulo ou submódulo marcado «em breve» em shell/modules.ts
const reDesabilitado = /disabled\b.*title=.*breve|title=.*breve.*disabled/;
// Manipulador vazio: pode atravessar linhas, por isso roda no arquivo inteiro.
const reVazio = /on(Click|Submit|Change)=\{\s*(\(\s*\)\s*=>\s*(\{\s*\}|undefined)|noop)\s*\}/g;

// Tira comentários de fim de linha (`// …`) e de bloco inline (`/* … */`, `{/* … */}`), mantendo as linhas.
export function semComentarios(linha) {
  return linha.replace(/\{\s*\/\*.*?\*\/\s*\}/g, "").replace(/\/\*.*?\*\//g, "").replace(/(^|\s)\/\/.*$/, "$1");
}

// Devolve as ocorrências de um texto: { linha, tipo, trecho } (uma por linha; comentários não contam).
export function varrer(texto) {
  const achados = [];
  const limpas = texto.split("\n").map((original) => {
    const ln = original.trim();
    return ln.startsWith("//") || ln.startsWith("*") || ln.startsWith("/*") ? "" : semComentarios(original);
  });
  limpas.forEach((cru, i) => {
    const ln = cru.trim();
    if (!ln) return;
    const n = normaliza(ln);
    let tipo = null;
    if (reToast.test(n)) tipo = "toast";
    else if (reHelper.test(n)) tipo = "helper";
    else if (reFlag.test(n)) tipo = "flag-modulo";
    else if (reDesabilitado.test(n)) tipo = "desabilitado";
    else if (reTexto.test(n)) tipo = "texto";
    if (tipo) achados.push({ linha: i + 1, tipo, trecho: ln });
  });
  const corpo = limpas.join("\n");
  for (const m of corpo.matchAll(reVazio)) {
    const linha = corpo.slice(0, m.index).split("\n").length;
    achados.push({ linha, tipo: "botao-sem-acao", trecho: m[0].replace(/\s+/g, " ") });
  }
  return achados.sort((x, y) => x.linha - y.linha);
}

// Lê a lista: ignora linhas vazias e # comentários; erra em linha malformada ou sem item.
export function lerLista(texto) {
  const entradas = [];
  const erros = [];
  texto.split("\n").forEach((l, i) => {
    if (!l.trim() || l.trim().startsWith("#")) return;
    const partes = l.split(" | ").map((p) => p.trim());
    if (partes.length !== 3 || partes.some((p) => !p)) {
      erros.push(`${arquivoLista}:${i + 1}: use «arquivo | trecho | item que resolve»`);
      return;
    }
    entradas.push({ arquivo: partes[0], trecho: normaliza(partes[1]), item: partes[2], usada: false, linha: i + 1 });
  });
  return { entradas, erros };
}

// Cruza as ocorrências de cada arquivo com a lista. Marca as entradas usadas.
export function conferir(ocorrencias, entradas) {
  const fora = [];
  for (const o of ocorrencias) {
    const n = normaliza(o.trecho);
    const e = entradas.filter((x) => x.arquivo === o.arquivo && n.includes(x.trecho));
    if (e.length === 0) fora.push(o);
    e.forEach((x) => (x.usada = true));
  }
  return { fora, obsoletas: entradas.filter((x) => !x.usada) };
}

function arquivos(dir, acc = []) {
  for (const nome of readdirSync(dir)) {
    const p = join(dir, nome);
    if (statSync(p).isDirectory()) arquivos(p, acc);
    else if (/\.(tsx?|jsx?)$/.test(nome) && !/\.(test|spec)\./.test(nome) && p !== join(raizWeb, "lib", "em-breve.ts")) acc.push(p);
  }
  return acc;
}

function main() {
  if (!existsSync(raizWeb) || !existsSync(arquivoLista)) {
    console.error(`Não achei ${raizWeb} ou ${arquivoLista}. Rode da raiz do repositório.`);
    process.exit(1);
  }
  const { entradas, erros } = lerLista(readFileSync(arquivoLista, "utf8"));
  const ocorrencias = [];
  for (const f of arquivos(raizWeb).sort()) {
    const rel = relative("apps/web/src", f).split("\\").join("/");
    for (const a of varrer(readFileSync(f, "utf8"))) ocorrencias.push({ ...a, arquivo: rel });
  }
  const { fora, obsoletas } = conferir(ocorrencias, entradas);

  for (const e of obsoletas) console.warn(`AVISO: ${arquivoLista}:${e.linha} não existe mais (${e.arquivo} | ${e.trecho}); tire da lista, item ${e.item} entregue.`);
  for (const e of erros) console.error(e);
  for (const o of fora) {
    console.error(`${o.arquivo}:${o.linha} [${o.tipo}] ${o.trecho.slice(0, 140)}`);
  }
  if (fora.length || erros.length) {
    console.error(`\n${fora.length} ocorrência(s) de «em breve» ou botão sem ação fora de ${arquivoLista}.`);
    console.error("Todo «em breve» precisa de um item do BACKLOG que o remova: acrescente a linha «arquivo | trecho | item» ou implemente a função.");
    process.exit(1);
  }
  console.log(`em-breve: ${ocorrencias.length} ocorrência(s), todas na lista (${entradas.length} entradas, ${obsoletas.length} obsoleta(s)).`);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) main();
