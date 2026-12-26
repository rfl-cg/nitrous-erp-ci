#!/usr/bin/env node
// COV-01: mapa de cobertura das rotas. Análise de texto, sem navegador e sem dependência.
// Lê as rotas de apps/web/src/router.tsx (e os destinos do dock em shell/modules.ts) e confere
// se algum spec de e2e/tests as abre (goto, href, toHaveURL ou texto de caminho).
// Modo AVISO: sempre sai com 0. O teto (scripts/cobertura-rotas.teto) só pode baixar.
import { readFileSync, readdirSync, writeFileSync, existsSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const RAIZ = join(dirname(fileURLToPath(import.meta.url)), "..");

/** Valores possíveis de uma variável de laço ou const vistos antes da posição `pos` do fonte. */
export function valoresDaVariavel(src, nome, pos) {
  const antes = src.slice(0, pos);
  // ([...] as ...).flatMap((nome) =>
  const reLaco = new RegExp(String.raw`\(\s*\[([^\]]*)\]\s*(?:as [^)]*)?\)\s*\.flatMap\(\s*\(?\s*${nome}\b`, "g");
  let laco = null;
  for (const m of antes.matchAll(reLaco)) laco = m;
  // const nome = cond ? "a" : "b";
  const str = String.raw`("[^"]*"|\x60[^\x60]*\x60)`;
  const reConst = new RegExp(String.raw`const\s+${nome}\s*=\s*[^?;]*\?\s*${str}\s*:\s*${str}`, "g");
  let cst = null;
  for (const m of antes.matchAll(reConst)) cst = m;
  if (cst && (!laco || cst.index > laco.index)) return [cst[1], cst[2]].map((s) => s.slice(1, -1));
  if (laco) return [...laco[1].matchAll(/["'`]([^"'`]*)["'`]|(\d+)/g)].map((m) => m[1] ?? m[2]);
  return [];
}

/** Expande `${var}` de um caminho com os valores conhecidos; devolve a lista de caminhos. */
function expandir(caminho, src, pos) {
  const m = caminho.match(/\$\{(\w+)\}/);
  if (!m) return [caminho];
  const valores = valoresDaVariavel(src, m[1], pos);
  return valores.flatMap((v) => expandir(caminho.replace(m[0], v), src, pos));
}

/** Rotas do router.tsx: [{ caminho, redirect }]. `/campo` é prefixo das filhas de `campo`.
 *  O array traz `.matches` (quantos `path:` achou) e `.vazios` (os que não expandiram para nenhuma rota). */
export function rotasDoRouter(src) {
  const saida = new Map();
  const re = /path:\s*(?:(["`])((?:(?!\1).)*)\1|(\w+))/g;
  let matches = 0;
  const vazios = [];
  for (const m of src.matchAll(re)) {
    matches++;
    const lista = m[2] !== undefined ? expandir(m[2], src, m.index) : valoresDaVariavel(src, m[3], m.index);
    if (!lista.length) vazios.push(m[2] ?? m[3]);
    const fimDaRota = src.slice(m.index).split("createRoute")[0];
    const redirect = /beforeLoad:\s*\(\)\s*=>\s*\{\s*throw redirect/.test(fimDaRota);
    const filhaDeCampo = /getParentRoute:\s*\(\)\s*=>\s*campo\b/.test(src.slice(Math.max(0, m.index - 80), m.index));
    for (const l of lista) {
      let c = l.startsWith("/") ? l : "/" + l;
      if (filhaDeCampo) c = c === "/" ? "/campo" : "/campo" + c;
      if (!saida.has(c)) saida.set(c, { caminho: c, redirect });
    }
  }
  return Object.assign([...saida.values()], { matches, vazios });
}

/** Destinos `to: "/x"` do modules.ts. */
export function destinosDoDock(src) {
  return [...new Set([...src.matchAll(/\bto:\s*"(\/[^"]*)"/g)].map((m) => m[1]))];
}

/** Valores literais de uma variável de laço do spec: `for (const v of [..])`, `[..].forEach((v)`, ou `for (const v of NOME)` com `const NOME = [..]`. */
function valoresNoSpec(src, nome, pos) {
  const antes = src.slice(0, pos);
  const lista = (txt) => [...txt.matchAll(/["'`]([^"'`$]*)["'`]/g)].map((m) => m[1]);
  let ult = null;
  for (const m of antes.matchAll(new RegExp(String.raw`for\s*\(\s*const\s+${nome}\s+of\s+(?:\[([^\]]*)\]|(\w+))`, "g"))) ult = m;
  for (const m of antes.matchAll(new RegExp(String.raw`\[([^\]]*)\]\s*(?:as const)?\)?\.(?:forEach|map|flatMap)\(\s*(?:async\s*)?\(?\s*${nome}\b`, "g"))) if (!ult || m.index > ult.index) ult = m;
  if (!ult) return [];
  if (ult[1] !== undefined) return lista(ult[1]);
  const id = ult[2];
  const d = [...src.matchAll(new RegExp(String.raw`const\s+${id}\b[^=]*=\s*\[([^\]]*)\]`, "g"))][0];
  return d ? lista(d[1]) : [];
}

const expandirSpec = (p, src, pos) => {
  const m = p.match(/\$\{(\w+)\}/);
  if (!m) return [p.replace(/\$\{[^}]*\}/g, "$x")];
  const v = valoresNoSpec(src, m[1], pos);
  if (!v.length) return expandirSpec(p.replace(m[0], "$x"), src, pos);
  return v.flatMap((x) => expandirSpec(p.replace(m[0], x), src, pos));
};

// Primeiro argumento de chamada de API (post/get/..., api.*, request.*): não abre tela.
const CHAMADA_API = /(?:\.(?:post|get|put|patch|delete|head|fetch)|\bfetch|\bapi\w*\.\w+|\brequest\w*\.\w+)\(\s*(?:\w+\s*\+\s*)?$|["'`](?:GET|POST|PUT|PATCH|DELETE)["'`]\s*,\s*$/;

/** Caminhos que um spec abre (goto, href, toHaveURL e textos de caminho; fora /v1, /api e chamadas de API).
 *  Valor: { goto, curinga } (curinga: sobrou `${...}` que o spec não resolve numa lista literal). */
export function caminhosDoSpec(src) {
  const achados = new Map();
  const anota = (p, goto) => {
    const antes = achados.get(p);
    achados.set(p, { goto: !!(antes?.goto || goto) });
  };
  for (const m of src.matchAll(/(["'`])(\/(?:(?!\1)[^\n])*)\1/g)) {
    const bruto = m[2];
    const base = bruto.split(/[?#]/)[0];
    if (/^\/(v1|api|assets)(\/|$)/.test(base) || /\s/.test(base)) continue;
    if (CHAMADA_API.test(src.slice(Math.max(0, m.index - 60), m.index))) continue;
    const goto = /goto\(\s*$/.test(src.slice(Math.max(0, m.index - 12), m.index));
    for (let p of expandirSpec(base, src, m.index)) {
      // "/vendas/" + id  → um segmento a mais
      if (p.length > 1 && p.endsWith("/") && /^\s*\+/.test(src.slice(m.index + m[0].length))) p += "$x";
      if (p.length > 1) p = p.replace(/\/+$/, "");
      anota(p, goto);
    }
  }
  // toHaveURL(/\/a\/b$/)
  for (const m of src.matchAll(/toHaveURL\(\s*\/((?:\\\/|[^/\n])+)\/[a-z]*\s*\)/g)) {
    let p = m[1].replace(/\\\//g, "/").replace(/^\^/, "").replace(/\$$/, "");
    p = p.replace(/\(\?:[^)]*\)\??|\[[^\]]*\]\+?|\\d\+?|\.\*|\\w\+?/g, "$x").replace(/\\/g, "");
    if (/^\/[\w$/.-]*$/.test(p)) anota(p.length > 1 ? p.replace(/\/+$/, "") : p, true);
  }
  return achados;
}

const segmentos = (p) => p.split("/").filter(Boolean);
const ehParam = (s) => s.startsWith("$");
const nParams = (r) => segmentos(r).filter(ehParam).length;
/** 0 não casa; 1 casa por igualdade ou por parâmetro; 2 casa só porque `$x` do spec serviu de curinga para segmento estático. */
function casa(rota, caminho) {
  const a = segmentos(rota), b = segmentos(caminho);
  if (a.length !== b.length) return 0;
  let curinga = false;
  for (let i = 0; i < a.length; i++) {
    if (ehParam(a[i]) || a[i] === b[i]) continue;
    if (b[i] === "$x" && i < b.length - 1) curinga = true;
    else return 0;
  }
  return curinga ? 2 : 1;
}

/** Cada caminho de spec abre a(s) rota(s) mais específica(s) (menos parâmetros) que ele casa.
 *  `soCuringa`: rotas que só um `${var}` sem lista literal alcançaria; não contam como cobertas. */
export function cobertura(rotas, caminhos) {
  const cobertas = new Set();
  const curingas = new Set();
  for (const [p, info] of caminhos) {
    if (p === "/" && !info.goto) continue;
    const exatas = rotas.filter((r) => casa(r, p) === 1);
    if (exatas.length) {
      const min = Math.min(...exatas.map(nParams));
      for (const r of exatas.filter((c) => nParams(c) === min)) cobertas.add(r);
    }
    for (const r of rotas) if (casa(r, p) === 2) curingas.add(r);
  }
  const soCuringa = [...curingas].filter((r) => !cobertas.has(r));
  return Object.assign(cobertas, { soCuringa });
}

// Parâmetros que aceitam palavra (não são ids): não entram na suspeita de erro de digitação.
const PARAM_PALAVRA = /^\$(grupo|modulo|etapa|token)$/;
/** Literais de spec que só casam uma rota de parâmetro com uma palavra no lugar do id (ex.: /fiscal/nfse/config). */
export function suspeitasDeDigitacao(rotas, caminhos) {
  const saida = [];
  for (const [p] of caminhos) {
    if (p.includes("$x")) continue;
    const casadas = rotas.filter((r) => casa(r, p) === 1 && !r.startsWith("/relatorios/$grupo"));
    if (!casadas.length || casadas.some((r) => nParams(r) === 0)) continue;
    const b = segmentos(p);
    const r = casadas[0];
    const palavra = segmentos(r).some((s, i) => ehParam(s) && !PARAM_PALAVRA.test(s) && /^[a-z][a-z-]*$/.test(b[i]));
    if (palavra) saida.push({ caminho: p, rota: r });
  }
  return saida;
}

/** Linhas `rota | motivo`; `#` comenta. */
export function lerExcecoes(txt) {
  const mapa = new Map();
  for (const l of txt.split("\n")) {
    const t = l.trim();
    if (!t || t.startsWith("#")) continue;
    const i = t.indexOf("|");
    mapa.set(i < 0 ? t : t.slice(0, i).trim(), i < 0 ? "" : t.slice(i + 1).trim());
  }
  return mapa;
}

export function analisar({ routerSrc, modulesSrc, specs, excecoes }) {
  const todas = rotasDoRouter(routerSrc);
  const redirects = new Set(todas.filter((r) => r.redirect).map((r) => r.caminho));
  const rotas = todas.filter((r) => !r.redirect).map((r) => r.caminho);
  const caminhos = new Map();
  const suspeitas = [];
  for (const s of specs) {
    const nome = typeof s === "string" ? "" : s.nome;
    const mapa = caminhosDoSpec(typeof s === "string" ? s : s.src);
    for (const [p, info] of mapa) caminhos.set(p, { goto: !!(caminhos.get(p)?.goto || info.goto) });
    for (const x of suspeitasDeDigitacao(rotas, mapa)) suspeitas.push({ ...x, spec: nome });
  }
  const cobertas = cobertura(rotas, caminhos);
  const semSpec = rotas.filter((r) => !cobertas.has(r));
  return {
    total: rotas.length,
    pathMatches: todas.matches,
    pathsVazios: todas.vazios,
    cobertas: cobertas.size,
    descobertas: semSpec.filter((r) => !excecoes.has(r)),
    excepcionadas: semSpec.filter((r) => excecoes.has(r)),
    soCuringa: cobertas.soCuringa.filter((r) => !excecoes.has(r)),
    suspeitas,
    excecoesObsoletas: [...excecoes.keys()].filter((r) => !rotas.includes(r) || cobertas.has(r)),
    dockSemRota: destinosDoDock(modulesSrc).filter((d) => !rotas.some((r) => casa(r, d)) && !redirects.has(d)),
  };
}

// Importância: vendas, financeiro e fiscal primeiro (a mesma ordem vale para docs/COBERTURA-ROTAS.md).
export const PRIORIDADE = ["/vendas", "/orcamentos", "/financeiro", "/fiscal", "/estoque", "/cadastros", "/itens", "/canais", "/relatorios", "/configuracoes"];
export const peso = (r) => {
  const i = PRIORIDADE.findIndex((p) => r === p || r.startsWith(p + "/"));
  return i < 0 ? PRIORIDADE.length : i;
};

function principal() {
  const lerTxt = (p) => readFileSync(join(RAIZ, p), "utf8");
  const dir = join(RAIZ, "e2e/tests");
  const specs = readdirSync(dir).filter((f) => f.endsWith(".ts")).map((f) => ({ nome: f, src: readFileSync(join(dir, f), "utf8") }));
  const exc = existsSync(join(RAIZ, "e2e/rotas-excecoes.txt")) ? lerExcecoes(lerTxt("e2e/rotas-excecoes.txt")) : new Map();
  const r = analisar({ routerSrc: lerTxt("apps/web/src/router.tsx"), modulesSrc: lerTxt("apps/web/src/shell/modules.ts"), specs, excecoes: exc });
  const ordenadas = [...r.descobertas].sort((a, b) => peso(a) - peso(b) || a.localeCompare(b));
  console.log(`cobertura de rotas: ${r.cobertas}/${r.total} abertas por algum spec (${r.excepcionadas.length} em exceção, ${r.descobertas.length} sem spec)`);
  if (ordenadas.length) console.log("sem spec:\n" + ordenadas.map((x) => "  " + x).join("\n"));
  console.log(`leitura do router: ${r.pathMatches} \`path:\` lidos, ${r.total} rotas (sem contar redirects)`);
  if (r.pathsVazios.length) console.log("AVISO: `path:` que não virou rota nenhuma (laço ou const não entendido): " + r.pathsVazios.join(", "));
  const totalArq = join(RAIZ, "scripts/cobertura-rotas.total");
  const guardado = existsSync(totalArq) ? parseInt(readFileSync(totalArq, "utf8"), 10) : null;
  if (r.total < 150 || (guardado !== null && r.total < guardado * 0.9)) console.log(`AVISO ALTO: só ${r.total} rotas lidas (guardado: ${guardado ?? "n/d"}, mínimo 150); o leitor do router.tsx pode ter quebrado e o resultado abaixo não vale`);
  else if (guardado !== null && r.total !== guardado && process.argv.includes("--baixar-teto")) { writeFileSync(totalArq, r.total + "\n"); console.log(`total guardado: ${guardado} -> ${r.total}`); }
  if (r.soCuringa.length) console.log("só via curinga (${var} sem lista literal no spec; NÃO contam como cobertas):\n" + r.soCuringa.map((x) => "  " + x).join("\n"));
  if (r.suspeitas.length) console.log("AVISO: literal de spec que só casa rota de parâmetro (suspeita de erro de digitação):\n" + r.suspeitas.map((x) => `  ${x.spec}: ${x.caminho} (casa ${x.rota})`).join("\n"));
  if (r.excecoesObsoletas.length) console.log("AVISO: exceção que não vale mais (rota some ou já coberta): " + r.excecoesObsoletas.join(", "));
  if (r.dockSemRota.length) console.log("AVISO: destino do dock sem rota: " + r.dockSemRota.join(", "));
  const tetoArq = join(RAIZ, "scripts/cobertura-rotas.teto");
  const teto = existsSync(tetoArq) ? parseInt(readFileSync(tetoArq, "utf8"), 10) : null;
  if (teto !== null && r.descobertas.length > teto) {
    console.log(`AVISO: ${r.descobertas.length} rotas sem spec, acima do teto ${teto}: rota nova precisa de spec ou exceção com motivo`);
  } else if (teto !== null && r.descobertas.length < teto) {
    if (process.argv.includes("--baixar-teto")) {
      writeFileSync(tetoArq, r.descobertas.length + "\n");
      console.log(`teto baixado de ${teto} para ${r.descobertas.length}`);
    } else console.log(`teto pode baixar de ${teto} para ${r.descobertas.length} (rode com --baixar-teto)`);
  }
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) principal();
