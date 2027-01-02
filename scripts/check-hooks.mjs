#!/usr/bin/env node
// Guarda do QUAL-08: regras dos ganchos do React no web (apps/web/eslint.config.js, só `react-hooks`).
// Roda o ESLint de apps/web e reprova:
//   - erro do lint: `rules-of-hooks` (gancho dentro de `if`, laço ou função comum), supressão que ninguém precisa
//     (`reportUnusedDisableDirectives`: o lint não acha nada ali) e supressão de regra que não existe;
//   - aviso de `exhaustive-deps` acima do teto do arquivo em scripts/check-hooks.teto.json (arquivo -> { max, motivo });
//     o teto só desce. Dependência a menos de propósito: escreva a supressão com motivo, não suba o teto;
//   - supressão (`eslint-disable…`) sem motivo: a regra vem seguida de ` -- motivo`, como em
//     `// eslint-disable-next-line react-hooks/exhaustive-deps -- só ao abrir` (mesma ideia do `x:ok motivo` do DUP-65).
//   - DUP-132: `new IntersectionObserver` e `setInterval(` em apps/web/src fora dos ganchos de lib/ (`useSecaoVisivel`, `useQuandoPerto`,
//     `useAgora`) reprovam; QUAL-27 fecha as formas `new window.`/`globalThis.`, `Reflect.construct`, `setInterval` sem parênteses e `["setInterval"]`; o que é de outro tipo fica no teto de scripts/check-hooks.observacao.teto.json (arquivo -> { max, motivo }).
//   - efeito que devolve a rolagem, a animação ou a reprodução (`useEffect(() => window.scrollTo(0, 0), [])`): nos navegadores
//     novos elas devolvem uma promessa, o React a toma pela limpeza e a tela quebra ao fechar. Ponha entre chaves (CEL-06).
// Uso: node scripts/check-hooks.mjs   (o `pnpm --filter @nitrous/web lint` roda só o ESLint, sem teto)
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join, relative } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const WEB = "apps/web";
const REGRA_TETO = "react-hooks/exhaustive-deps";
// QUAL-27: a forma de escrever observador e relógio. `new` com cadeia `a.b.` (globalThis., window.) e parêntese opcional;
// `Reflect.construct(…IntersectionObserver…)`; `setInterval` como valor (`const t = setInterval`); `["setInterval"]` entre aspas.
// QUAL-28: só uma cadeia de propriedades pode continuar em outra linha.
// O cast precisa fechar antes do ponto, sem atravessar uma nova instrução.
const NOVO_OBSERVADOR = /\b(?:new\b|Reflect\s*\.\s*construct\s*\()\s*(?:\(\s*)?(?:\(\s*[\w$]+\s+as\s+(?:typeof\s+)?[\w$.]+\s*\)\s*\.\s*)?(?:[\w$]+\s*\.\s*)*IntersectionObserver\b/g;
const SETINTERVAL_VALOR = /(?<!\btypeof\s+(?:[\w$]+\s*\.\s*)*)\bsetInterval\b/; // `typeof setInterval` é tipo (ReturnType<typeof setInterval>), não uso
const NOME_ENTRE_COLCHETES = /\[\s*(["'`])(setInterval|IntersectionObserver)\1\s*\]/g;
const GANCHOS_DE_OBSERVACAO = ["apps/web/src/lib/secao-visivel.ts", "apps/web/src/lib/quando-perto.ts", "apps/web/src/lib/agora.ts"];
const DIRETIVA = /(?:\/\/|\/\*)\s*(eslint-disable(?:-next-line|-line)?)\b(.*?)(?:\*\/|$)/g;

/** Supressões sem regra ou sem ` -- motivo` (motivo com 3 letras ou mais): [{ linha, trecho }]. Só vale em comentário. */
export function semMotivo(fonte) {
  const linhas = fonte.split("\n");
  const codigo = tira(fonte).split("\n");
  const achados = [];
  linhas.forEach((l, i) => {
    for (const m of l.matchAll(DIRETIVA)) {
      if (codigo[i].slice(m.index, m.index + 2) === "//" || codigo[i].slice(m.index, m.index + 2) === "/*") continue; // dentro de texto
      const [regras, ...resto] = m[2].split(/\s--\s/);
      const motivo = resto.join(" -- ").trim();
      if (!regras.trim() || motivo.replace(/[^\p{L}]/gu, "").length < 3) achados.push({ linha: i + 1, trecho: l.trim().slice(0, 140) });
    }
  });
  return achados;
}

// a seta sem chaves (nem `void`, nem outra seta) cujo corpo é a chamada que devolve promessa
const EFEITO_DEVOLVE = /\buse(?:Layout|Insertion)?Effect\(\s*\(\)\s*=>(?!\s*(?:\{|void\b|\())\s*[^;{}()]*\.\s*(?:scroll(?:To|By|IntoView)?|animate|play)\s*\(/g;

/** Efeitos cuja «limpeza» seria a promessa da rolagem, da animação ou da reprodução: [{ linha, trecho }]. */
export function efeitoQueDevolve(fonte) {
  const codigo = tira(fonte);
  return [...codigo.matchAll(EFEITO_DEVOLVE)].map((m) => ({ linha: codigo.slice(0, m.index).split("\n").length, trecho: m[0].replace(/\s+/g, " ").slice(0, 140) }));
}

/**
 * Linhas que escrevem observador ou relógio à mão (QUAL-27 amplia o DUP-132): [{ linha, trecho }]. Comentário e texto não contam.
 * Limite: o alias de classe (`const C = window.IntersectionObserver; new C()`) não é visto; o `setInterval` como valor, sim.
 */
export function observacaoManual(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  if (!/IntersectionObserver|setInterval/.test(fonte)) return achados;
  const codigo = tira(fonte, { semTextos: true, manterInterpolacao: true });
  const observadores = codigo.matchAll(NOVO_OBSERVADOR);
  let proximo = observadores.next().value;
  let inicio = 0;
  codigo.split("\n").forEach((s, i) => {
    const fim = inicio + s.length;
    const observador = proximo && proximo.index < fim;
    while (proximo && proximo.index < fim) proximo = observadores.next().value;
    inicio = fim + 1;
    // O varredor preserva posições. Confira o nome original só onde há colchetes em código.
    const porChave = [...orig[i].matchAll(NOME_ENTRE_COLCHETES)].some((m) => s[m.index] === "[");
    const acha = observador || SETINTERVAL_VALOR.test(s) || porChave;
    if (acha) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}

/** DUP-132: observação e relógio só pelos ganchos de lib/. `fontes`: { rel: texto }; `teto`: arquivo -> { max, motivo }. */
export function avaliarObservacao(fontes, teto) {
  const uso = {};
  for (const [rel, fonte] of Object.entries(fontes)) {
    if (GANCHOS_DE_OBSERVACAO.includes(rel)) continue;
    const a = observacaoManual(fonte);
    if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
  }
  return compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} \`new IntersectionObserver\`/\`setInterval\` escrito(s) à mão. Use useSecaoVisivel, useQuandoPerto ou useAgora (apps/web/src/lib); se for de outro tipo, ponha no teto de scripts/check-hooks.observacao.teto.json com o motivo.\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} ocorrência(s), o teto é ${max}. Use os ganchos de apps/web/src/lib (useSecaoVisivel, useQuandoPerto, useAgora).\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} ocorrência(s), o teto é ${max}; baixe o teto em scripts/check-hooks.observacao.teto.json.`,
    sumiu: (arq) => `${arq}: sem \`IntersectionObserver\`/\`setInterval\` à mão; tire do teto em scripts/check-hooks.observacao.teto.json.`,
  });
}

/** Carrega o ESLint instalado em apps/web (o guarda roda da raiz, sem dependência própria). */
async function carregarESLint(raiz) {
  const req = createRequire(join(raiz, WEB, "package.json"));
  let caminho;
  try {
    caminho = req.resolve("eslint");
  } catch {
    console.error("check-hooks: ESLint não encontrado em apps/web/node_modules; rode `pnpm install` na raiz do worktree.");
    process.exit(2);
  }
  const mod = await import(pathToFileURL(caminho).href);
  return mod.ESLint ?? mod.default.ESLint;
}

/**
 * Roda o lint de apps/web. `textos` ([{ caminho, codigo }], caminho relativo à raiz) lintam trechos plantados no lugar da
 * árvore (testes do guarda). Devolve os resultados do ESLint.
 */
export async function lintar(raiz, { textos } = {}) {
  const ESLint = await carregarESLint(raiz);
  const cwd = join(raiz, WEB);
  if (textos) {
    const eslint = new ESLint({ cwd });
    const r = [];
    for (const t of textos) r.push(...(await eslint.lintText(t.codigo, { filePath: join(raiz, t.caminho) })));
    return r;
  }
  const eslint = new ESLint({ cwd, cache: true, cacheLocation: join(cwd, "node_modules", ".cache", "eslint-hooks") });
  return eslint.lintFiles(["src"]);
}

/** Junta os resultados do lint, as supressões sem motivo (`fontes`: { rel: texto }) e o teto: { erros, avisos, total }. */
export function avaliar(resultados, { raiz, teto, fontes = {} }) {
  const erros = [];
  const uso = {};
  for (const r of resultados) {
    const rel = relative(raiz, r.filePath).split("\\").join("/");
    for (const m of r.messages) {
      const onde = `${rel}:${m.line ?? 0}`;
      if (m.severity === 1 && m.ruleId === REGRA_TETO) (uso[rel] ??= []).push(`${onde} ${m.message}`);
      else if (!m.ruleId) erros.push(`${onde}: ${m.message} Apague a supressão (ou corrija a regra citada).`);
      else erros.push(`${onde}: ${m.ruleId}: ${m.message}`);
    }
  }
  for (const [rel, fonte] of Object.entries(fontes)) {
    for (const a of efeitoQueDevolve(fonte)) erros.push(`${rel}:${a.linha}: o efeito devolve uma promessa como limpeza e a tela quebra ao fechar. Ponha o corpo entre chaves.\n  ${a.trecho}`);
    for (const a of semMotivo(fonte)) erros.push(`${rel}:${a.linha}: supressão sem motivo. Escreva a regra e ` + "` -- motivo` (ex.: `// eslint-disable-next-line react-hooks/exhaustive-deps -- só ao abrir`).\n  " + a.trecho);
  }
  const r = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} aviso(s) de ${REGRA_TETO} fora do teto. Ponha a dependência que falta ou, se faltar de propósito, suprima a linha com motivo.\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} aviso(s) de ${REGRA_TETO}, o teto é ${max}. Ponha a dependência que falta ou suprima a linha com motivo.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} aviso(s) de ${REGRA_TETO}, o teto é ${max}; baixe o teto em scripts/check-hooks.teto.json.`,
    sumiu: (arq) => `${arq}: sem aviso de ${REGRA_TETO}; tire do teto em scripts/check-hooks.teto.json.`,
  });
  return { erros: [...erros, ...r.erros], avisos: r.avisos, total: Object.values(uso).reduce((a, b) => a + b.length, 0) };
}

/** Fontes do web para a busca de supressão sem motivo: { rel: texto }. */
export function fontesDoWeb(raiz) {
  const fontes = {};
  for (const arq of arquivosDe(join(raiz, WEB, "src"))) fontes[relative(raiz, arq).split("\\").join("/")] = readFileSync(arq, "utf8");
  return fontes;
}

/** Confere a pasta `raiz` do repositório: lint inteiro, supressões e teto. */
export async function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-hooks.teto.json"))) {
  const fontes = fontesDoWeb(raiz);
  const r = avaliar(await lintar(raiz), { raiz, teto, fontes });
  const o = avaliarObservacao(fontes, lerTeto(join(raiz, "scripts", "check-hooks.observacao.teto.json")));
  return { ...r, erros: [...r.erros, ...o.erros], avisos: [...r.avisos, ...o.avisos] };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = await verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  console.log(`check-hooks: ok (${r.total} aviso(s) de ${REGRA_TETO} no teto)`);
}
