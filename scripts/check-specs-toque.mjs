#!/usr/bin/env node
// Guarda TEST-16 (e TEST-48): spec de toque que não roda nos perfis de toque, e asserção amarrada ao nome do perfil.
// A regex `toque` de e2e/playwright.config.ts decide só pelo nome do arquivo (`mobile-*`, `painel`, `fiscal-homologacao`, `acesso-confirmacao`, `acesso-sessoes`). Um spec que
// usa `isMobile`, `hasTouch`, `semRolagemLateral` ou o helper `perfil` mas tem outro nome roda só no desktop, sem aviso (regra 12).
// Reprova: (a) spec FORA da regex com esses sinais; (b) `project.name ===`/`!==` com nome de perfil de toque (regra 12: teste novo
// não amarra a asserção ao nome do perfil; use `isMobile` e a largura); (c) TEST-48: `project.name`/`projeto.name` comparado a "desktop" (`!== "desktop"`,
// `=== "desktop" ? …`). O computador é o perfil de mouse, mas um perfil novo de computador (2560 px) ou um tablet com mouse quebraria o spec: decida pelo
// `perfil(info).toque` (ou `larguras`, `contextoDoPerfil(browser, info, { desktop: true })`) de helpers/perfil.ts, que deriva de `hasTouch`. O e-mail com `${info.project.name}` e o
// `project.use.hasTouch` não são comparação e passam. A parte (c) não tem exceção (o teto por arquivo do TEST-48 zerou no TEST-49 e o arquivo sumiu): só `// toque:ok motivo`.
// TEST-55: a parte (b)/(c) lê o arquivo inteiro (a comparação pode quebrar em linhas) e entende o nome do projeto por: `project.name`, `project["name"]`,
// um apelido de um nível (`const p = info.project` → `p.name`; `const n = info.project.name` → `n`; `const { name } = info.project`, com ou sem `name: n`) e os
// usos além do `===`: `switch (nome) { case "desktop": }`, `[...].includes(nome)`/`.has`, `nome.startsWith|endsWith|includes|match(...)` e `/celular/.test(nome)`
// com um nome de perfil (`desktop`, `celular`, `tablet`...). Limite: o apelido de um apelido, o nome guardado num objeto ou passado a outra função e o nome
// transformado antes da comparação (`.replace`, `.split`, `.slice`, `String(...)`) não são seguidos; e um `name`/`nome` solto que não é do projeto mas
// é comparado a «celular»/«tablet» acusa (falso positivo possível em dado de produto: use `// toque:ok motivo`).
// Exceção: um comentário `// toque:ok motivo` no spec (o motivo é obrigatório). A guarda lê a regex do config (não a copia).
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { imprimir } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PERFIS_TOQUE = ["celular-pequeno", "celular", "tablet-retrato", "tablet-paisagem", "tablet-1024"];
const SINAL = /\b(?:isMobile|hasTouch|semRolagemLateral\w*)\b|from\s+["']\.\/helpers\/perfil["']/;
// TEST-48/55: o nome do projeto comparado a um perfil, nas duas ordens (`project.name !== "desktop"`, `"desktop" === projeto.name`), ou usado em `switch`,
// `includes`, `startsWith`, `.test`... junto de um nome de perfil. O nome vem de `project.name`/`projeto.name`/`project["name"]` ou de um apelido
// (`const nome = projeto.name`, `const { name } = info.project`, `const p = info.project` → `p.name`): `nome` e `name` soltos também valem.
const PALAVRAS = [...new Set(["desktop", ...PERFIS_TOQUE].flatMap((p) => [p, ...p.split("-")]))].sort((a, b) => b.length - a.length).join("|");
const TOQUE_NO_TEXTO = /celular|tablet|pequeno|retrato|paisagem|1024/;
const COMPARA = String.raw`\s*[!=]==?\s*`;
const LIT = (nomes) => String.raw`["'\`](?:${nomes})["'\`]`;
const LIT_DESKTOP = LIT("desktop");
const LIT_TOQUE = LIT(PERFIS_TOQUE.join("|"));
const LIT_PALAVRA = String.raw`["'\`][^"'\`\n]*(?:${PALAVRAS})[^"'\`\n]*["'\`]`;
const METODOS_DE_TEXTO = "startsWith|endsWith|includes|indexOf|lastIndexOf|match|matchAll|search|localeCompare";
const escapa = (id) => id.replace(/\$/g, "\\$");
const ID = String.raw`[\w$]+`;
const CADEIA = String.raw`(?:${ID}\s*(?:\(\s*\))?\s*\??\.\s*)*`; // `info.`, `test.info().`

/** Os apelidos de um nível do projeto e do nome dele, lidos do arquivo inteiro (já sem comentários). */
function apelidosDe(t) {
  const projetos = new Set(["project", "projeto"]);
  const nomes = new Set(["nome", "name"]);
  const itens = (lista) => { // `name`, `name: n`, `name = x`, `name: n = x`
    for (const it of lista.split(",")) {
      const m = it.trim().match(/^name\s*(?::\s*([\w$]+))?\s*(?:=[\s\S]*)?$/);
      if (m) nomes.add(m[1] ?? "name");
    }
  };
  for (const m of t.matchAll(new RegExp(String.raw`(?:const|let|var)\s+(${ID})\s*(?::[^=;\n]+)?=\s*${CADEIA}(?:project|projeto)!?(?![\w$])(?!\s*(?:\?\.|\.|\[))`, "g"))) projetos.add(m[1]);
  for (const m of t.matchAll(new RegExp(String.raw`\bproject\s*:\s*(${ID})\s*[,}=]`, "g"))) projetos.add(m[1]);
  const proj = [...projetos].map(escapa).join("|");
  const PROJ = String.raw`(?:\b(?:project|projeto)|(?<![\w$.])(?:${proj}))`;
  for (const m of t.matchAll(new RegExp(String.raw`(?:const|let|var)\s+(${ID})\s*(?::[^=;\n]+)?=\s*\(?\s*${CADEIA}${PROJ}\s*(?:\?\.\s*name|\.\s*name|\??\.?\s*\[\s*["'\`]name["'\`]\s*\])(?![\w$])`, "g"))) nomes.add(m[1]);
  for (const m of t.matchAll(new RegExp(String.raw`(?:const|let|var)\s*\{([^}]*)\}\s*(?::[^=;\n]+)?=\s*${CADEIA}${PROJ}(?![\w$])(?!\s*(?:\?\.|\.|\[))`, "g"))) itens(m[1]);
  for (const m of t.matchAll(/\bproject\s*:\s*\{([^}]*)\}/g)) itens(m[1]);
  return { proj, nomes: [...nomes].map(escapa).join("|") };
}

/** As expressões que valem como «o nome do projeto» no arquivo: `NOMEX` aceita `.toLowerCase()` e afins depois. */
function expressoesDoNome(t) {
  const { proj, nomes } = apelidosDe(t);
  const PROJ = String.raw`(?:\b(?:project|projeto)|(?<![\w$.])(?:${proj}))`;
  const NOME = String.raw`(?:${PROJ}\s*\??\.\s*name(?![\w$])|${PROJ}\s*\??\.?\s*\[\s*["'\`]name["'\`]\s*\]|(?<![\w$.])(?:${nomes})(?![\w$]))`;
  return String.raw`${NOME}(?:\s*\??\.\s*(?:toLowerCase|toUpperCase|trim|toString)\(\s*\))*`;
}

/** Os usos do nome do projeto que decidem por perfil: [{ indice, tipo: "amarra" | "desktop" }] (sem tirar duplicados). */
function usosDoNome(t) {
  const N = expressoesDoNome(t);
  const achados = [];
  const acha = (regex, tipo) => { for (const m of t.matchAll(new RegExp(regex, "g"))) achados.push({ indice: m.index, tipo: tipo ?? (TOQUE_NO_TEXTO.test(m[0]) ? "amarra" : "desktop") }); };
  // comparação (também quebrada em linhas): `nome !== "desktop"`, `"celular" === nome`
  acha(`${N}${COMPARA}${LIT_DESKTOP}|${LIT_DESKTOP}${COMPARA}${CADEIA}${N}`, "desktop");
  acha(`${N}${COMPARA}${LIT_TOQUE}|${LIT_TOQUE}${COMPARA}${CADEIA}${N}`, "amarra");
  // `nome.startsWith("tablet")`, `nome.includes("celular")`, `nome.match(/^tablet/)`
  acha(String.raw`${N}\s*\??\.\s*(?:${METODOS_DE_TEXTO})\s*\([^)]*?(?:${PALAVRAS})`);
  // `/celular/.test(nome)`, `new RegExp("tablet").test(nome)`
  acha(String.raw`(?:\/[^\/\n]*(?:${PALAVRAS})[^\/\n]*\/[a-z]*|${LIT_PALAVRA}\s*\))\s*\??\.\s*(?:test|exec)\s*\(\s*${CADEIA}${N}`);
  // `["celular", "tablet-retrato"].includes(nome)`, `new Set([...]).has(nome)`
  acha(String.raw`\[[^\]]*?${LIT_PALAVRA}[^\]]*\]\s*\)?\s*\??\.\s*(?:includes|indexOf|some|find|has)\s*\(\s*${CADEIA}${N}`);
  // `switch (nome) { case "desktop": ... }`
  for (const m of t.matchAll(new RegExp(String.raw`\bswitch\s*\(\s*${CADEIA}${N}\s*\)\s*\{`, "g"))) {
    let fundo = 1, i = m.index + m[0].length;
    while (i < t.length && fundo > 0) { if (t[i] === "{") fundo++; else if (t[i] === "}") fundo--; i++; }
    const casos = [...t.slice(m.index + m[0].length, i).matchAll(new RegExp(String.raw`\bcase\s+(${LIT_PALAVRA})`, "g"))];
    if (casos.length) achados.push({ indice: m.index, tipo: casos.some((c) => TOQUE_NO_TEXTO.test(c[1])) ? "amarra" : "desktop" });
  }
  return achados;
}
// o único dono dessa decisão: helpers/perfil.ts
const DONO_PERFIL = "e2e/tests/helpers/perfil.ts";
const LIBERADO = /\/\/\s*toque:ok[ \t]+\S/;

/** Extrai a regex `toque` de e2e/playwright.config.ts (`const toque = /.../;`). */
export function lerRegexToque(config) {
  const m = config.match(/^\s*const\s+toque\s*=\s*\/(.+)\/([a-z]*)\s*;/m);
  if (!m) throw new Error("check-specs-toque: não achei `const toque = /.../;` em e2e/playwright.config.ts");
  return new RegExp(m[1], m[2]);
}

/** Achados de um spec: [{ tipo: "fora" | "amarra" | "desktop", linha, trecho }]. Vazio se liberado com `// toque:ok motivo`. */
export function analisar(fonte, caminho, regexToque) {
  if (LIBERADO.test(fonte)) return [];
  const orig = fonte.split("\n");
  const dentro = regexToque.test(caminho);
  const dono = caminho.endsWith(DONO_PERFIL);
  // o nome do projeto: arquivo inteiro (a comparação pode quebrar em linhas), uma marca por linha, a de toque primeiro
  const t = tira(fonte, { manterRegex: true });
  const porLinha = new Map();
  for (const u of usosDoNome(t)) {
    if (u.tipo === "desktop" && dono) continue;
    const linha = t.slice(0, u.indice).split("\n").length;
    if (porLinha.get(linha) !== "amarra") porLinha.set(linha, u.tipo);
  }
  const achados = [...porLinha].sort((x, y) => x[0] - y[0]).map(([linha, tipo]) => ({ tipo, linha, trecho: orig[linha - 1].trim().slice(0, 140) }));
  // um achado «fora» por spec basta: o conserto é um só (renomear ou liberar)
  if (!dentro) {
    const i = tira(fonte).split("\n").findIndex((l, n) => !porLinha.has(n + 1) && SINAL.test(l));
    if (i >= 0) achados.push({ tipo: "fora", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const regex = lerRegexToque(readFileSync(join(raiz, "e2e", "playwright.config.ts"), "utf8"));
  const erros = [];
  for (const arq of arquivosDe(join(raiz, "e2e", "tests"))) {
    const rel = relative(raiz, arq);
    if (!rel.endsWith(".ts")) continue;
    const eSpec = rel.endsWith(".spec.ts");
    for (const a of analisar(readFileSync(arq, "utf8"), rel, regex)) {
      if (a.tipo === "desktop") erros.push(`${rel}:${a.linha} compara o nome do projeto a "desktop" (${a.trecho}): use \`perfil(info).toque\`, \`perfil(info).larguras\` ou \`contextoDoPerfil(browser, info, { desktop: true })\` de helpers/perfil.ts (TEST-48), ou \`// toque:ok motivo\`.`);
      else if (!eSpec) continue; // helpers só entram na parte do nome do projeto
      else erros.push(a.tipo === "fora"
        ? `${rel}:${a.linha} usa toque/perfil (${a.trecho}) mas não casa com a regex \`toque\` do playwright.config.ts: renomeie para mobile-*.spec.ts ou acrescente \`// toque:ok motivo\`.`
        : `${rel}:${a.linha} amarra a asserção ao nome de um perfil de toque (${a.trecho}): use isMobile e a largura, ou \`// toque:ok motivo\`.`);
    }
  }
  const falhou = imprimir({ erros, avisos: [] }, { cabecalho: `ERRO: problema(s) de spec de toque (TEST-16, TEST-48, TEST-55):`, prefixoErro: " " });
  if (falhou) process.exit(1);
  console.log("check-specs-toque: ok (todo spec de toque roda nos perfis de toque ou tem // toque:ok motivo; nenhum arquivo compara o nome do projeto a \"desktop\")");
}
