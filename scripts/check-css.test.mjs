// Testa o scripts/check-css.mjs com CSS sintético bom e ruim. Rode: node --test scripts/check-css.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar, compararComTeto } from "./check-css.mjs";

const GUARDA = "@media (prefers-reduced-motion: reduce) { *, *::before { animation-duration: 1ms !important; } }";
const regras = (css, extra = "") => analisar([{ arquivo: "t.css", css: css + extra + GUARDA }]).map((a) => a.regra);

test("CSS bom passa: cores, opacity, transform, máscara com gradiente", () => {
  const css = `.a { transition: background-color 120ms, border-color 120ms, color 120ms, opacity 1s, transform .2s var(--ease); }
  .b { transition: visibility 0s linear var(--base); }
  .c { mask-image: linear-gradient(to right, transparent, #000); -webkit-mask-image: linear-gradient(#000, #000); }
  @keyframes k { from { opacity: 0; transform: translateY(4px); } }
  @media (prefers-reduced-motion: reduce) { @keyframes k { from { opacity: 0; } } }`;
  assert.deepEqual(regras(css), []);
});

test("linear-gradient fora de mask-image reprova", () => {
  assert.deepEqual(regras(".x { background: linear-gradient(#fff, #000); }"), ["gradiente"]);
  assert.deepEqual(regras(".x { background-image: radial-gradient(#fff, #000); }"), ["gradiente"]);
});

test("backdrop-filter reprova", () => {
  assert.deepEqual(regras(".x { backdrop-filter: blur(8px); }"), ["vidro"]);
  assert.deepEqual(regras(".x { -webkit-backdrop-filter: blur(8px); }"), ["vidro"]);
});

test("transição de propriedade de layout reprova, inclusive em lista, all e transition-property", () => {
  assert.deepEqual(regras(".x { transition: width .2s; }"), ["anima-layout"]);
  assert.deepEqual(regras(".x { transition: color .2s, max-height 200ms var(--ease); }"), ["anima-layout"]);
  assert.deepEqual(regras(".x { transition: margin-left .2s ease; }"), ["anima-layout"]);
  assert.deepEqual(regras(".x { transition: all .2s; }"), ["anima-layout"]);
  assert.deepEqual(regras(".x { transition-property: grid-template-rows, opacity; }"), ["anima-layout"]);
  assert.deepEqual(regras("@keyframes k { to { height: 0; } }"), ["anima-layout"]);
});

test("@keyframes com transform sem versão em reduce reprova; em no-preference ou com reduce passa", () => {
  assert.deepEqual(regras("@keyframes k { to { transform: rotate(1turn); } }"), ["keyframes-sem-reduzir"]);
  assert.deepEqual(regras("@media (prefers-reduced-motion: no-preference) { @keyframes k { to { transform: rotate(1turn); } } }"), []);
  assert.deepEqual(regras("@keyframes k { to { transform: scale(0); } } @media (prefers-reduced-motion: reduce) { @keyframes k { to { opacity: 0; } } }"), []);
});

test("sem a regra global de reduce, reprova", () => {
  const r = analisar([{ arquivo: "t.css", css: ".x { color: red; }" }]).map((a) => a.regra);
  assert.deepEqual(r, ["sem-guarda-global"]);
});

test("comentários e data URIs com ponto e vírgula não confundem a leitura", () => {
  const css = `/* background: linear-gradient(#fff,#000); */ .x { background: url("data:image/svg+xml;utf8,<svg/>"); color: red; }`;
  assert.deepEqual(regras(css), []);
});

test("teto: no teto passa, acima reprova, abaixo avisa", () => {
  const achados = analisar([{ arquivo: "a.css", css: ".x { transition: box-shadow .2s; }" + GUARDA }]);
  assert.equal(compararComTeto(achados, {}).erros.length, 1);
  assert.equal(compararComTeto(achados, { "anima-layout": { "a.css": { max: 1, motivo: "x" } } }).erros.length, 0);
  const abaixo = compararComTeto(achados, { "anima-layout": { "a.css": { max: 3, motivo: "x" } } });
  assert.equal(abaixo.erros.length, 0);
  assert.equal(abaixo.avisos.length, 1);
});

test("translate/scale/rotate individuais em @keyframes contam como transform", () => {
  assert.deepEqual(regras("@keyframes k { to { rotate: 1turn; } }"), ["keyframes-sem-reduzir"]);
  assert.deepEqual(regras("@keyframes k { to { translate: 0 4px; } }"), ["keyframes-sem-reduzir"]);
});

test("var() no lugar da propriedade da transição é sinalizado", () => {
  assert.deepEqual(regras(".x { transition: var(--prop) .2s; }"), ["anima-layout"]);
  assert.deepEqual(regras(".x { transition: opacity var(--fast) var(--ease); }"), []);
});

test("keyframes só usado em no-preference, ou com o seletor redefinido em reduce, passa", () => {
  const kf = "@keyframes k { to { transform: scale(0); } }";
  assert.deepEqual(regras(kf + "@media (prefers-reduced-motion: no-preference) { .a { animation: k 1s; } }"), []);
  assert.deepEqual(regras(kf + ".a { animation: k 1s; } @media (prefers-reduced-motion: reduce) { .a { animation: none; } }"), []);
  assert.deepEqual(regras(kf + ".a { animation: k 1s; }"), ["keyframes-sem-reduzir"]);
  // `reduce` com `:not(...)` no seletor cobre o mesmo seletor sem o `:not`
  assert.deepEqual(regras(kf + ".a { animation: k 1s; } @media (prefers-reduced-motion: reduce) { .a:not(.b) { animation-name: fade; } }"), []);
  assert.deepEqual(regras(kf + ".a { animation: k 1s; } @media (prefers-reduced-motion: reduce) { .c { animation: none; } }"), ["keyframes-sem-reduzir"]);
});

test("classes Tailwind e gradiente em string de .tsx reprovam; código normal passa", () => {
  const r = (jsx) => analisar([{ arquivo: "apps/web/src/a.tsx", jsx }, { arquivo: "apps/web/src/g.css", css: GUARDA }]).map((a) => a.regra);
  assert.deepEqual(r('<div className="p-2 text-sm hover:bg-muted transition-colors" />'), []);
  assert.deepEqual(r('<div className="bg-gradient-to-r from-a to-b" />'), ["gradiente-ou-vidro-em-tsx"]);
  assert.deepEqual(r('<div className="md:backdrop-blur-sm" />'), ["gradiente-ou-vidro-em-tsx"]);
  assert.deepEqual(r('<div className="transition-all" />'), ["gradiente-ou-vidro-em-tsx"]);
  assert.ok(r('<div className="bg-[linear-gradient(red,blue)]" />').length >= 1);
  assert.deepEqual(r('<div style={{ background: "linear-gradient(red, blue)" }} />'), ["gradiente-ou-vidro-em-tsx"]);
});

test("cada app precisa da própria regra global de reduce", () => {
  const r = analisar([
    { arquivo: "apps/web/src/a.css", css: GUARDA },
    { arquivo: "apps/console/src/b.css", css: ".x { color: red; }" },
  ]);
  assert.deepEqual(r.map((a) => [a.regra, a.arquivo]), [["sem-guarda-global", "apps/console"]]);
});

test("css-global-em-pagina: regra de página que abre em classe compartilhada reprova; com raiz ou amarrada passa", () => {
  const pg = (css, arquivo = "apps/web/src/pages/x/x.css") => analisar([{ arquivo, css: `${css}\n@media (prefers-reduced-motion: reduce) { * { animation-duration: 1ms !important; } }` }]).filter((a) => a.regra === "css-global-em-pagina");
  assert.equal(pg("@media (max-width: 760px) { .table-wrap { overflow: visible; } }").length, 1);
  assert.equal(pg(".toolbar .btn, .x-busca .btn { min-height: 44px; }").length, 1);
  assert.equal(pg("td { height: auto; }").length, 1);
  assert.equal(pg("@media (max-width: 760px) { .x-raiz .table-wrap { overflow: visible; } }").length, 0);
  assert.equal(pg("@media print { body:has(.x-raiz) .page { padding: 0; } }").length, 0);
  assert.equal(pg(".modal:has(.perm-grupo) .btn { min-height: 44px; }").length, 0);
  assert.equal(pg(".toolbar .visao { gap: 4px; }").length, 0);
  assert.equal(pg(".table-wrap { overflow: visible; }", "apps/web/src/styles.css").length, 0, "só CSS de página");
});

test("campo-sem-foco: campo em moldura sem outline e sem foco reprova; com :focus-within, :focus ou exceção passa", () => {
  const r = (css, arquivo = "apps/web/src/pages/x/x.css") => analisar([{ arquivo, css: `${css}\n${GUARDA}` }]).filter((a) => a.regra === "campo-sem-foco");
  const sem = ".x-busca { border: 1px solid red; }\n.x-busca input { border: 0; outline: 0; }";
  assert.equal(r(sem).length, 1);
  assert.equal(r(".x-busca > input { outline: none; }").length, 1);
  assert.equal(r(".a .b textarea { outline: none !important; }").length, 1);
  assert.equal(r(sem + "\n.x-busca:focus-within { border-color: var(--accent); }").length, 0);
  assert.equal(r(sem + "\n.x-busca input:focus { box-shadow: 0 0 0 3px red; }").length, 0);
  assert.equal(r(sem + "\n.x-busca input:focus-visible { box-shadow: 0 0 0 3px red; }").length, 0);
  assert.equal(r(".x-busca input { outline: 0; }\n.x-busca form:focus-within { border-color: red; }").length, 0);
  // a regra de foco pode estar em outro arquivo do mesmo app
  const dois = analisar([{ arquivo: "apps/web/src/a.css", css: ".x-busca input { outline: 0; }" }, { arquivo: "apps/web/src/b.css", css: ".x-busca:focus-within { border-color: red; }" + GUARDA }]);
  assert.equal(dois.filter((a) => a.regra === "campo-sem-foco").length, 0);
  // outra moldura com foco não cobre esta
  assert.equal(r(".x-busca input { outline: 0; }\n.y-busca:focus-within { border-color: red; }").length, 1);
  // exceção justificada, na linha ou na anterior
  assert.equal(r("/* foco: paleta, o diálogo é a moldura */\n.x-busca input { outline: 0; }").length, 0);
  assert.equal(r(".x-busca input { outline: 0; } /* foco: motivo */").length, 0);
  // não são campos em moldura: título, classe do próprio campo, outline visível
  assert.equal(r(".x h2 { outline: 0; }").length, 0);
  assert.equal(r(".dfa-otp { outline: 0; }").length, 0);
  assert.equal(r(".x-busca input { outline: 2px solid red; }").length, 0);
  assert.equal(r(".x-busca input:focus { outline: 0; }").length, 0);
});

test("anima-fundo (UI-15): @keyframes de background reprova; de opacity passa", () => {
  assert.deepEqual(regras("@keyframes flash { 0% { background: red; } 100% { background: white; } }"), ["anima-fundo", "anima-fundo"]);
  assert.deepEqual(regras("@keyframes flash { from { background-color: red; } }"), ["anima-fundo"]);
  assert.deepEqual(regras("@keyframes flash { from { opacity: 1; } to { opacity: 0; } }"), []);
  assert.deepEqual(regras(".a { background: red; transition: background-color 120ms; }"), []);
});
