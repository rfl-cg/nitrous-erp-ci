// Guarda de CSS da regra 6 do AGENTS.md («sem gradientes nem glassmorphism; animação só com transform/opacity;
// respeitar prefers-reduced-motion»). Lê todo `*.css` e todo `<style>` (em .tsx/.ts/.html) sob apps/web/src e apps/console/src (cada app é conferido por si).
//   node scripts/check-css.mjs [pasta ...]      # padrão: apps/web/src e apps/console/src; teto em scripts/check-css.teto.json
//   CHECK_CSS_LISTA=1 node scripts/check-css.mjs   # lista cada ocorrência conhecida (candidatas a correção)
//
// O que reprova:
//   gradiente       `*-gradient(` fora de `mask-image`/`mask` (máscara de rolagem não pinta nada).
//   vidro           `backdrop-filter`.
//   anima-layout    transition (e @keyframes) de propriedade de layout: width, height, min/max-*, top, left, right,
//                   bottom, inset, margin*, padding*, grid-template*, flex*, gap, além de `all`, `box-shadow` e `filter`
//                   (docs/DESIGN-UI.md §2, item 3).
//   keyframes-sem-reduzir  @keyframes que desloca/escala/gira (`transform`) e não tem o mesmo nome dentro de
//                   `@media (prefers-reduced-motion: reduce)` e cuja animação não está toda em `no-preference` nem tem o seletor
//                   redefinido (animation: none/outra) dentro de `reduce`. Além disso, algum CSS
//                   precisa trazer a regra global de `reduce` que corta `animation-duration` (styles.css traz).
//
//   anima-fundo     (UI-15) @keyframes que anima `background*` (pinta a cada quadro, não é composto). Realce que muda de cor vira camada
//                   (::after) com `opacity` (veja o realce `.filled` em styles.css). Sem teto: não entra caso novo.
//
//   css-global-em-pagina  (UI-09) regra de CSS de página (`apps/*/src/pages/**/*.css`) cujo seletor COMEÇA numa classe ou tag
//                   compartilhada (`.table-wrap`, `.toolbar`, `.pager`, `.page`, `.page-head`, `.pop`, `.empty-state`, `.card`, `.btn`,
//                   `.modal`, `.fgrid`, `table`, `th`, `td`, `header.top`, `nav.dock`…) sem raiz da página na frente. O CSS de página
//                   fica carregado na sessão inteira depois da primeira visita: regra assim muda as outras telas (foi o que fez
//                   o `.table-wrap` do relatorios.css transbordar no celular). Escopo: `.minha-raiz .table-wrap { ... }` (a raiz pode
//                   ser `display: contents`) ou `body:has(.minha-raiz) .page`. Exceção: entra no teto com o motivo.
//
//   campo-sem-foco  (A11Y-05) `X input|textarea|select { outline: 0|none }` sem outra regra no app com `X:focus-within` (ou
//                   `X ... :focus-within`) nem `X input:focus` / `X input:focus-visible`. A regra global de foco (`:focus-visible`)
//                   é desligada, e quem navega pelo teclado perde o lugar (WCAG 2.4.7). Em campo dentro de moldura, a moldura
//                   desenha o anel no `:focus-within`. Exceção consciente: comentário `/* foco: motivo */` na linha da
//                   declaração ou na anterior; ou entra no teto com o motivo.
//
//   gradiente-ou-vidro-em-tsx  classes Tailwind `bg-gradient-*`, `backdrop-blur-*`, `transition-all`, `bg-[...gradient(` e
//                   `*-gradient(` em string/style de .tsx/.ts. Leitura por texto: não vê classe montada por concatenação.
// Limites: `transition: var(--x)` com a propriedade dentro de var() não dá para conferir e é contado em anima-layout
// (declare a propriedade por extenso); `animation` só é conferida pelos @keyframes que usa.
//
// Decisão: cores (background-color, border-color, color, outline-color, fill, stroke), `opacity` e `visibility` com
// atraso podem transicionar; não reprovam. Só layout, `all`, sombra e filtro contam.
//
// Teto: o que já existe hoje fica em scripts/check-css.teto.json, por regra e arquivo, com o motivo. Passar do teto reprova;
// ficar abaixo avisa que o teto pode baixar. Item novo não entra no teto sem justificar no PR. Corrigir o visual é outra
// tarefa (regra 11): este script só impede que piore.
import { existsSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe } from "./lib/varredor.mjs";
import { achatarTeto, chave, compararComTeto as compararComTetoBase, imprimir, lerTeto, partes } from "./lib/teto.mjs";

const LAYOUT = /^(?:(?:min|max)-)?(?:width|height)$|^(?:top|left|right|bottom|inset(?:-[a-z]+)*|gap|row-gap|column-gap)$|^(?:margin|padding)(?:-[a-z]+)*$|^grid-template(?:-[a-z]+)*$|^flex(?:-[a-z]+)*$|^(?:all|box-shadow|filter)$/;
const MASCARA = /^(?:-webkit-)?mask(?:-image)?$/;
const TEMPO = /^-?[\d.]+m?s$/;
const CURVA = /^(?:ease|ease-in|ease-out|ease-in-out|linear|step-start|step-end|allow-discrete|normal|cubic-bezier\(.*|steps\(.*|-?[\d.]+)$/;

// Tira comentários e lê o CSS em declarações com o contexto (pilha de preâmbulos de blocos) e a linha.
export function lerDeclaracoes(css, linhaBase = 1) {
  const src = css.replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, " "));
  const decls = [];
  const pilha = [];
  let atual = "";
  let inicio = 0;
  let parens = 0;
  let aspas = "";
  const linhaDe = (i) => linhaBase + (src.slice(0, i).match(/\n/g)?.length ?? 0);
  const fechaDecl = () => {
    const t = atual.trim();
    atual = "";
    const m = t.match(/^([-\w]+)\s*:\s*([\s\S]*)$/);
    if (m && pilha.length) decls.push({ prop: m[1].toLowerCase(), valor: m[2].trim(), ctx: [...pilha], linha: linhaDe(inicio) });
  };
  for (let i = 0; i < src.length; i++) {
    const c = src[i];
    if (aspas) {
      atual += c;
      if (c === "\\") atual += src[++i] ?? "";
      else if (c === aspas) aspas = "";
      continue;
    }
    if (c === '"' || c === "'") { aspas = c; atual += c; continue; }
    if (c === "(") parens++;
    if (c === ")") parens = Math.max(0, parens - 1);
    if (parens === 0 && c === "{") { pilha.push(atual.trim().replace(/\s+/g, " ")); atual = ""; inicio = i + 1; continue; }
    if (parens === 0 && c === ";") { fechaDecl(); inicio = i + 1; continue; }
    if (parens === 0 && c === "}") { fechaDecl(); pilha.pop(); inicio = i + 1; continue; }
    if (!atual.trim()) inicio = i;
    atual += c;
  }
  return decls;
}

// Propriedades de uma transition: o item de cada vírgula (no nível de cima) tem o nome entre tempos, curvas e var().
function propsDeTransicao(prop, valor) {
  if (prop === "transition-property") return valor.split(",").map((s) => s.trim().toLowerCase());
  if (prop !== "transition") return [];
  const itens = [];
  let nivel = 0;
  let atual = "";
  for (const c of valor) {
    if (c === "(") nivel++;
    if (c === ")") nivel--;
    if (c === "," && nivel === 0) { itens.push(atual); atual = ""; } else atual += c;
  }
  itens.push(atual);
  return itens
    .map((it) => {
      const toks = it.trim().toLowerCase().match(/(?:[^\s(]+\([^)]*\)|\S+)/g) ?? [];
      const cand = toks.filter((t) => !TEMPO.test(t) && !CURVA.test(t));
      return cand.find((t) => !t.startsWith("var(")) ?? cand[0] ?? "";
    })
    .filter(Boolean);
}

// Seletores que NÃO podem abrir uma regra de CSS de página: classes/tags de uso geral do shell e da biblioteca de UI.
const COMPARTILHADO = /^(?:\.(?:table-wrap|toolbar|pager|page|page-head|pop|empty-state|card|btn|modal|modal-overlay|fgrid|field|chip|tag|badge)|(?:table|thead|tbody|tfoot|tr|th|td|header\.top|nav\.dock))(?![-\w])/;
// A regra já se amarra a algo da própria página quando traz outra classe que não é do conjunto compartilhado nem de estado
// (`.toolbar .visao`, `.modal:has(.perm-grupo) .btn`) ou um `[aria-label]`/`[data-*]`: só vale para aquele conteúdo.
const GENERICAS = new Set(["table-wrap", "toolbar", "pager", "page", "page-head", "pop", "empty-state", "card", "btn", "modal", "modal-overlay", "fgrid", "field", "chip", "tag", "badge", "primary", "ghost", "danger", "open", "right", "active", "on", "sheet", "top", "dock"]);
const amarrado = (sel) => /:has\(|\[(?:aria-label|data-)/.test(sel) || [...sel.matchAll(/\.([-\w]+)/g)].some((m) => !GENERICAS.has(m[1]));
const emPagina = (arquivo) => /(?:^|\/)src\/pages\/.*\.css$/.test(arquivo);
// Seletores (separados por vírgula, fora de parênteses) de uma regra de CSS: o último preâmbulo que não é at-rule.
export function seletoresDe(ctx) {
  const pre = ctx[ctx.length - 1] ?? "";
  if (pre.startsWith("@")) return [];
  const out = [];
  let prof = 0, atual = "";
  for (const c of pre) {
    if (c === "(" || c === "[") prof++;
    else if (c === ")" || c === "]") prof--;
    if (c === "," && !prof) { out.push(atual.trim()); atual = ""; } else atual += c;
  }
  out.push(atual.trim());
  return out.filter(Boolean);
}

// `X input|textarea|select` (descendente ou filho direto, com X não vazio) é o seletor de um campo dentro de uma moldura X.
const CAMPO_EM_MOLDURA = /^(.+?)\s*(?:>|\s)\s*(?:input|textarea|select)(?:[.:#[][^\s]*)?$/;
const SEM_OUTLINE = /^(?:0|none)(?:\s*!important)?$/i;
const norm = (s) => s.replace(/\s*>\s*/g, " > ").replace(/\s+/g, " ").trim();
// Alguma regra do app dá indicador de foco à moldura `x` (ou ao campo dentro dela)?
function temFoco(x, todos) {
  return todos.some((sel) => {
    if (!sel.startsWith(x)) return false;
    const resto = sel.slice(x.length);
    return /^(?:\s.*)?:focus-within(?![-\w])/.test(resto) || /^\s(?:>\s)?(?:input|textarea|select)\S*:focus(?:-visible)?(?![-\w])/.test(resto);
  });
}

const emReduce = (ctx) => ctx.some((p) => /prefers-reduced-motion\s*:\s*reduce/i.test(p));
const emSemPreferencia = (ctx) => ctx.some((p) => /prefers-reduced-motion\s*:\s*no-preference/i.test(p));
const nomeKeyframes = (ctx) => ctx.map((p) => p.match(/^@(?:-webkit-)?keyframes\s+([-\w]+)/i)?.[1]).find(Boolean);

// Devolve as ocorrências [{regra, arquivo, linha, detalhe}] de um conjunto de fontes [{arquivo, css, linha?}].
// Classes Tailwind e estilos em linha que quebram a regra 6, em .tsx/.ts. Leitura por texto: pega o uso direto
// (`bg-gradient-to-r`, `backdrop-blur-md`, `transition-all`, `bg-[linear-gradient(...)]`, `style={{ background: "linear-gradient(" }}`),
// não classes montadas por concatenação.
const PROIBIDAS = [
  [/(?<![\w-])(?:[\w-]+:)*bg-gradient-to-\w+/g, "bg-gradient-*"],
  [/(?<![\w-])(?:[\w-]+:)*backdrop-blur(?:-[\w[\]./]+)?/g, "backdrop-blur-*"],
  [/(?<![\w-])(?:[\w-]+:)*transition-all(?![\w-])/g, "transition-all"],
  [/(?<![\w-])(?:[\w-]+:)*bg-\[[^\]]*gradient\(/g, "bg-[...gradient(]"],
  [/(?:linear|radial|conic)-gradient\(/g, "gradient( em string/style"],
];
function classesProibidas(arquivo, txt) {
  const out = [];
  for (const [re, nome] of PROIBIDAS) {
    for (const m of txt.matchAll(re)) {
      // <style> embutido é lido como CSS pelas outras regras; não conte duas vezes.
      out.push({ regra: "gradiente-ou-vidro-em-tsx", arquivo, linha: txt.slice(0, m.index).split("\n").length, detalhe: nome });
    }
  }
  return out;
}

// Cada app (apps/web, apps/console) é conferido por si: nome em reduce e regra global valem dentro do próprio app.
export function analisar(fontes) {
  const grupos = new Map();
  for (const f of fontes) {
    const k = f.arquivo.split("/").slice(0, 2).join("/");
    if (!grupos.has(k)) grupos.set(k, []);
    grupos.get(k).push(f);
  }
  return [...grupos.entries()].flatMap(([k, fs]) => analisarApp(fs, k));
}

function analisarApp(fontes, app) {
  const achados = [];
  const frames = [];
  const reduceNomes = new Set();
  let guardaGlobal = false;
  const usos = []; // animation/animation-name que citam um keyframes: { texto, np, sels }
  const reduceSels = new Set(); // seletores que a regra `reduce` redefine ou desliga (animation: none/outra)
  // `:not(...)` sai da comparação: `.modal:not(.sheet)` em `reduce` cobre o `.modal` da animação (a exceção é uma variante que
  // tem a própria animação, como a folha no celular).
  const camposSemOutline = []; // { x, sel, arquivo, linha }
  const seletoresFoco = [];
  const seletores = (ctx) => (ctx[ctx.length - 1] ?? "").split(",").map((x) => x.trim().replace(/:not\([^)]*\)/g, "")).filter(Boolean);
  for (const { arquivo, css, linha = 1, jsx } of fontes) {
    if (jsx !== undefined) { achados.push(...classesProibidas(arquivo, jsx)); continue; }
    const vistosSel = new Set();
    const linhas = css.split("\n");
    for (const d of lerDeclaracoes(css, linha)) {
      if (emPagina(arquivo)) {
        for (const sel of seletoresDe(d.ctx)) {
          const k = `${d.ctx.join("|")}|${sel}`;
          if (COMPARTILHADO.test(sel) && !amarrado(sel) && !vistosSel.has(k)) { vistosSel.add(k); achados.push({ regra: "css-global-em-pagina", arquivo, linha: d.linha, detalhe: sel.slice(0, 70) }); }
        }
      }
      for (const sel of seletoresDe(d.ctx)) {
        const n = norm(sel);
        if (/:focus/.test(n)) seletoresFoco.push(n);
        const m = n.match(CAMPO_EM_MOLDURA);
        if (d.prop === "outline" && SEM_OUTLINE.test(d.valor) && m && !n.includes(":focus")) {
          const k = `${d.ctx.join("|")}|${n}`;
          const rel = d.linha - linha;
          const justificado = [linhas[rel], linhas[rel - 1]].some((l) => /\/\*\s*foco:/.test(l ?? ""));
          if (!justificado && !vistosSel.has(k)) { vistosSel.add(k); camposSemOutline.push({ x: m[1], arquivo, linha: d.linha, detalhe: n.slice(0, 70) }); }
        }
      }
      const ach = (regra, detalhe) => achados.push({ regra, arquivo, linha: d.linha, detalhe });
      if (/-gradient\(/i.test(d.valor) && !MASCARA.test(d.prop)) ach("gradiente", `${d.prop}: ${d.valor.slice(0, 60)}`);
      if (/^(?:-webkit-)?backdrop-filter$/.test(d.prop)) ach("vidro", `${d.prop}: ${d.valor}`);
      for (const p of propsDeTransicao(d.prop, d.valor)) {
        if (LAYOUT.test(p)) ach("anima-layout", `${d.prop} de ${p}`);
        else if (/^var\(/.test(p)) ach("anima-layout", `${d.prop} com propriedade em var() (não dá para conferir)`);
      }
      const kf = nomeKeyframes(d.ctx);
      if (!kf && /^animation(?:-name)?$/.test(d.prop)) {
        if (emReduce(d.ctx)) seletores(d.ctx).forEach((x) => reduceSels.add(x));
        else usos.push({ valor: d.valor, np: emSemPreferencia(d.ctx), sels: seletores(d.ctx) });
      }
      if (kf) {
        if (LAYOUT.test(d.prop) && d.prop !== "all") ach("anima-layout", `@keyframes ${kf} anima ${d.prop}`);
        if (/^background(?:-color|-image)?$/.test(d.prop)) ach("anima-fundo", `@keyframes ${kf} anima ${d.prop}`);
        if (emReduce(d.ctx)) reduceNomes.add(kf);
        else if (/^(?:transform|translate|scale|rotate)$/.test(d.prop) && !/^none$/i.test(d.valor) && !emSemPreferencia(d.ctx)) frames.push({ kf, arquivo, linha: d.linha });
      } else if (emReduce(d.ctx) && /^animation(?:-duration)?$/.test(d.prop) && /\b1ms\b|\bnone\b/.test(d.valor) && d.ctx.some((p) => p.startsWith("*"))) {
        guardaGlobal = true;
      }
    }
  }
  for (const c of camposSemOutline) {
    if (!temFoco(c.x, seletoresFoco)) achados.push({ regra: "campo-sem-foco", arquivo: c.arquivo, linha: c.linha, detalhe: `${c.detalhe} (sem ${c.x}:focus-within nem ${c.x} input:focus)` });
  }
  const vistos = new Set();
  for (const f of frames) {
    const chave = `${f.arquivo}|${f.kf}`;
    if (vistos.has(chave) || reduceNomes.has(f.kf)) continue;
    // Coberto: toda animação que usa este keyframes está em no-preference, ou o `reduce` redefine o mesmo seletor.
    const doKf = usos.filter((u) => new RegExp(`(^|[\\s,])${f.kf}([\\s,;]|$)`).test(u.valor));
    if (doKf.length && doKf.every((u) => u.np || u.sels.some((x) => reduceSels.has(x)))) continue;
    vistos.add(chave);
    achados.push({ regra: "keyframes-sem-reduzir", arquivo: f.arquivo, linha: f.linha, detalhe: `@keyframes ${f.kf} usa transform e não tem versão em reduce` });
  }
  if (!guardaGlobal) achados.push({ regra: "sem-guarda-global", arquivo: app, linha: 0, detalhe: "falta a regra global `@media (prefers-reduced-motion: reduce) { *, ... { animation-duration: 1ms } }`" });
  return achados;
}

export function lerFontes(raizes, base = process.cwd()) {
  const fontes = [];
  for (const raiz of raizes) {
    for (const p of arquivosDe(raiz, { extensoes: /\.(css|tsx?|html)$/ })) {
      const txt = readFileSync(p, "utf8");
      const arquivo = relative(base, p).split("\\").join("/");
      if (p.endsWith(".css")) { fontes.push({ arquivo, css: txt }); continue; }
      if (/\.tsx?$/.test(p)) fontes.push({ arquivo, jsx: txt.replace(/<style[^>]*>[\s\S]*?<\/style>/g, "") });
      // <style> embutido (ex.: janela de impressão): `${...}` vira um valor neutro para não quebrar a leitura.
      for (const m of txt.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)) {
        const linha = txt.slice(0, m.index).split("\n").length;
        fontes.push({ arquivo, css: m[1].replace(/\$\{[^}]*\}/g, "0"), linha });
      }
    }
  }
  return fontes;
}

// Compara com o teto { regra: { arquivo: { max, motivo } } }. Passou do teto = erro; abaixo = aviso.
export function compararComTeto(achados, teto = {}) {
  // Agrupa por regra e, dentro dela, por arquivo (a ordem das mensagens).
  const nested = {};
  for (const a of achados) ((nested[a.regra] ??= {})[a.arquivo] ??= []).push(a);
  const uso = {};
  for (const [regra, porArq] of Object.entries(nested)) for (const [arq, lista] of Object.entries(porArq)) uso[chave(regra, arq)] = lista;
  return compararComTetoBase(uso, achatarTeto(teto), {
    acima: (k, lista, max) => { const [regra, arq] = partes(k); return `${regra}: ${arq} tem ${lista.length} (teto ${max}):\n` + lista.map((a) => `    ${arq}:${a.linha}  ${a.detalhe}`).join("\n"); },
    abaixo: (k, lista, max) => { const [regra, arq] = partes(k); return `${regra}: ${arq} caiu para ${lista.length} (teto ${max}); baixe o teto em scripts/check-css.teto.json`; },
    sumiu: (k) => { const [regra, arq] = partes(k); return `${regra}: ${arq} não tem mais ocorrências; remova do teto`; },
  });
}

function principal() {
  const args = process.argv.slice(2);
  const raizes = args.length ? args : ["apps/web/src", "apps/console/src"];
  const caminhoTeto = process.env.CHECK_CSS_TETO ?? fileURLToPath(new URL("./check-css.teto.json", import.meta.url));
  const teto = lerTeto(caminhoTeto);
  for (const r of raizes) {
    if (!existsSync(r)) { console.error(`Pasta não existe: ${r}`); process.exit(1); }
  }
  const fontes = lerFontes(raizes);
  const achados = analisar(fontes);
  const { erros, avisos } = compararComTeto(achados, teto);
  const porRegra = {};
  for (const a of achados) porRegra[a.regra] = (porRegra[a.regra] ?? 0) + 1;
  console.log(`check-css: ${fontes.length} fontes; ocorrências por regra (todas, com teto): ${JSON.stringify(porRegra)}`);
  if (process.env.CHECK_CSS_LISTA) for (const a of achados) console.log(`  ${a.regra}  ${a.arquivo}:${a.linha}  ${a.detalhe}`);
  if (imprimir({ erros, avisos }, { canalAviso: "log", cabecalho: "\ncheck-css reprovou (regra 6 do AGENTS.md):", prefixoErro: " " })) process.exit(1);
  console.log("check-css: dentro do teto.");
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) principal();
