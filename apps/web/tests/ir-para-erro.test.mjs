// UX-22: a conta da rolagem até o campo com erro (ui/viewport-formulario.ts), o anúncio e o alvo do foco (lib/ir-para-erro.ts).
import assert from "node:assert/strict";
import test from "node:test";
import { QUADROS_ATE_APARECER, alvoDoFoco, mensagemDoErro, quandoAparecer, rotuloDoCampo, textoDoAnuncio } from "../src/lib/ir-para-erro.ts";
import { ajusteRolagem, rolarAteCampo } from "../src/ui/viewport-formulario.ts";
import { aplicarTamanho } from "../src/lib/tamanho-tela.ts";

const livre = { cima: 70, baixo: 600 }; // topo fixo até 70 px; barra de salvar ou teclado a partir de 600 px

test("campo inteiro na área livre: não rola, em nenhum modo", () => {
  assert.equal(ajusteRolagem({ top: 100, bottom: 140 }, livre), 0);
  assert.equal(ajusteRolagem({ top: 100, bottom: 140 }, livre, "centro"), 0);
  assert.equal(ajusteRolagem({ top: 70, bottom: 600 }, livre, "centro"), 0);
});

test("mínimo: só o necessário, para baixo ou para cima (o comportamento de antes do foco no toque)", () => {
  assert.equal(ajusteRolagem({ top: 2000, bottom: 2040 }, livre), 1440);
  assert.equal(ajusteRolagem({ top: 590, bottom: 630 }, livre), 30);
  assert.equal(ajusteRolagem({ top: 40, bottom: 80 }, livre), -30);
  assert.equal(ajusteRolagem({ top: -500, bottom: -460 }, livre), -570);
});

test("centro: campo fora da área vai ao meio dela (abaixo da dobra, atrás do teclado ou acima, sob o topo)", () => {
  const meio = (livre.cima + livre.baixo) / 2; // 335
  assert.equal(ajusteRolagem({ top: 2000, bottom: 2040 }, livre, "centro"), 2020 - meio);
  assert.equal(ajusteRolagem({ top: 590, bottom: 630 }, livre, "centro"), 610 - meio);
  assert.equal(ajusteRolagem({ top: -500, bottom: -460 }, livre, "centro"), -480 - meio);
});

test("campo mais alto que a área livre: o topo do campo no topo da área, nos dois modos", () => {
  assert.equal(ajusteRolagem({ top: 900, bottom: 1600 }, livre), 830);
  assert.equal(ajusteRolagem({ top: 900, bottom: 1600 }, livre, "centro"), 830);
  assert.equal(ajusteRolagem({ top: 0, bottom: 700 }, livre, "centro"), -70);
});

// A-01 / TAMANHO-62: a 125%, `element.scrollBy(100)` anda 125 px na tela e `window.scrollBy(100)` anda 100.
test("com zoom, dentro de uma caixa a rolagem vai em px de CSS e na janela em px da tela", () => {
  const na = { caixa: [], janela: [] };
  const antes = { document: globalThis.document, window: globalThis.window, getComputedStyle: globalThis.getComputedStyle };
  globalThis.document = { documentElement: { dataset: {}, style: { setProperty() {}, removeProperty() {} } }, body: {}, querySelector: () => null };
  globalThis.window = { innerWidth: 1920, innerHeight: 1080, scrollBy: (o) => na.janela.push(o.top) };
  globalThis.getComputedStyle = () => ({ overflowY: "auto" });
  try {
    aplicarTamanho(125);
    const campo = (pai, top) => ({ parentElement: pai, closest: () => ({}), getBoundingClientRect: () => ({ top, bottom: top + 40 }) });
    const caixa = { parentElement: null, scrollHeight: 2000, clientHeight: 500, getBoundingClientRect: () => ({ top: 100, bottom: 700 }), scrollBy: (o) => na.caixa.push(o.top) };
    rolarAteCampo(campo(caixa, 1000), "instant"); // área livre 112–688, meio 400; o campo está em 1020: faltam 620 px de tela
    rolarAteCampo(campo(null, 2000), "instant"); // área livre 12–1068, meio 540: faltam 1480
    assert.deepEqual(na, { caixa: [620 / 1.25], janela: [1480] });
  } finally {
    aplicarTamanho(100);
    Object.assign(globalThis, antes);
  }
});

test("anúncio ao leitor de tela diz o rótulo do campo", () => {
  assert.equal(textoDoAnuncio("Observação"), "Corrija o campo: Observação");
  assert.equal(textoDoAnuncio(""), "Corrija o campo destacado");
});

// UX-22c: a marca do erro pode ser só a mensagem (`small.err`). Um DOM mínimo (sem jsdom: os testes são de `node`)
// com o subconjunto de seletores que o gancho usa: tag, `.classe`, `[attr]`, `[attr="v"]`, `:not(...)` e listas.
const compostos = (sel) => sel.split(",").map((s) => s.trim());
function casa(el, simples) {
  const nots = [...simples.matchAll(/:not\(([^)]*)\)/g)].map((m) => m[1]);
  const base = simples.replace(/:not\(([^)]*)\)/g, "");
  if (nots.some((n) => casa(el, n))) return false;
  const tag = base.match(/^[a-z]+/)?.[0];
  if (tag && el.tag !== tag) return false;
  for (const [, c] of base.matchAll(/\.([\w-]+)/g)) if (!el.classes.includes(c)) return false;
  for (const [, a, v] of base.matchAll(/\[([\w-]+)(?:="([^"]*)")?\]/g)) {
    if (!(a in el.attrs) || (v !== undefined && el.attrs[a] !== v)) return false;
  }
  return true;
}
class El {
  constructor(tag, { classes = [], attrs = {}, texto = "", visivel = true } = {}, filhos = []) {
    Object.assign(this, { tag, classes, attrs, texto, vis: visivel, filhos, parentElement: null });
    for (const f of filhos) f.parentElement = this;
  }
  get textContent() { return this.texto + this.filhos.map((f) => f.textContent).join(""); }
  get id() { return this.attrs.id ?? ""; }
  getAttribute(a) { return this.attrs[a] ?? null; }
  getClientRects() { return this.vis ? [{}] : []; }
  matches(sel) { return compostos(sel).some((s) => casa(this, s)); }
  closest(sel) { for (let e = this; e; e = e.parentElement) if (e.matches(sel)) return e; return null; }
  querySelectorAll(sel) { return this.filhos.flatMap((f) => [...(f.matches(sel) ? [f] : []), ...f.querySelectorAll(sel)]); }
  querySelector(sel) { return this.querySelectorAll(sel)[0] ?? null; }
}
const h = (tag, props, ...filhos) => new El(tag, props, filhos);

test("mensagem numa célula: o foco vai ao campo da célula e o anúncio diz o rótulo dele", () => {
  const input = h("input", { classes: ["cell", "num"], attrs: { "aria-label": "Percentual da parcela 1" } });
  const err = h("small", { classes: ["err"], texto: "A soma deve dar 100%." });
  h("tr", {}, h("td", {}, input, err));
  assert.equal(alvoDoFoco(err), input);
  assert.equal(rotuloDoCampo(err, input), "Percentual da parcela 1");
});

test("célula com dois campos: ganha o marcado com aria-invalid; sem marca, o primeiro visível", () => {
  const dias = h("input", { attrs: { "aria-label": "Dia do mês" } });
  const meses = h("input", { attrs: { "aria-label": "Meses depois", "aria-invalid": "true" } });
  const err = h("small", { classes: ["err"] });
  h("td", {}, h("div", {}, dias, h("label", {}, meses)), err);
  assert.equal(alvoDoFoco(err), meses);
  delete meses.attrs["aria-invalid"];
  assert.equal(alvoDoFoco(err), dias);
  dias.vis = false;
  assert.equal(alvoDoFoco(err), meses);
});

test("mensagem na legend: o foco vai ao primeiro rádio do fieldset e, sem rótulo, o anúncio é a mensagem", () => {
  const radio = h("input", { attrs: { type: "radio" } });
  const err = h("small", { classes: ["err"], texto: " Escolha o tipo de anúncio." });
  h("fieldset", {}, h("legend", { texto: "Tipo de anúncio" }, err), h("label", {}, radio));
  assert.equal(alvoDoFoco(err), radio);
  assert.equal(rotuloDoCampo(err, radio), "");
  assert.equal(mensagemDoErro(err), "Escolha o tipo de anúncio.");
  assert.equal(textoDoAnuncio(rotuloDoCampo(err, radio), mensagemDoErro(err)), "Escolha o tipo de anúncio.");
});

test("lista de opções no bloco do campo (.f): o foco vai à primeira opção; controles desativados e ocultos não contam", () => {
  const desligado = h("button", { attrs: { disabled: "" } });
  const oculto = h("input", { attrs: { type: "hidden" } });
  const opcao = h("button", { attrs: { role: "option" } });
  const err = h("small", { classes: ["err"], texto: "Escolha a categoria." });
  h("div", { classes: ["f"] }, h("span", { texto: "Categoria" }), oculto, desligado, h("ul", {}, h("li", {}, opcao)), err);
  assert.equal(alvoDoFoco(err), opcao);
});

test("sem contêiner nem controle: nenhum foco e o anúncio cai na mensagem; o próprio campo focável continua o alvo", () => {
  const err = h("small", { classes: ["err"], texto: "Erro solto." });
  h("div", {}, err);
  assert.equal(alvoDoFoco(err), null);
  assert.equal(textoDoAnuncio("", mensagemDoErro(err)), "Erro solto.");
  const input = h("input", { attrs: { "aria-label": "Nome" } });
  assert.equal(alvoDoFoco(input), input);
  const field = h("label", { classes: ["f", "has-error"] }, h("span", { texto: "Nome" }), input, h("small", { classes: ["err"], texto: "Informe o nome." }));
  assert.equal(alvoDoFoco(field), input);
  assert.equal(mensagemDoErro(field), "Informe o nome.");
});

test("campo composto (`<div class=\"f\">`, UX-75): o anúncio usa o título, como no <label>", () => {
  const input = h("input", { attrs: { "aria-label": "outro nome" } });
  const campo = h("div", { classes: ["f"] }, h("span", { texto: "CNPJ" }), input);
  assert.equal(rotuloDoCampo(campo, input), "CNPJ");
});

// FOCO-75: um relógio de quadros na mão: `pintar()` roda o que foi pedido com `requestAnimationFrame`.
function comQuadros(corpo, rodar) {
  const antes = { document: globalThis.document, requestAnimationFrame: globalThis.requestAnimationFrame, cancelAnimationFrame: globalThis.cancelAnimationFrame };
  const fila = new Map();
  let id = 0;
  globalThis.document = corpo;
  globalThis.requestAnimationFrame = (f) => (fila.set(++id, f), id);
  globalThis.cancelAnimationFrame = (n) => fila.delete(n);
  const pintar = () => { const agora = [...fila.values()]; fila.clear(); agora.forEach((f) => f()); return agora.length; };
  try { rodar(pintar); } finally { Object.assign(globalThis, antes); }
}

test("FOCO-75: aba do campo com erro que demora alguns quadros para aparecer: vai ao campo quando ela aparece, uma vez só", () => {
  const campo = h("label", { classes: ["f", "has-error"], visivel: false });
  comQuadros(h("body", {}, campo), (pintar) => {
    const achados = [];
    quandoAparecer(".has-error", undefined, (c) => achados.push(c));
    pintar(); pintar();
    assert.deepEqual(achados, []);
    campo.vis = true;
    pintar();
    assert.deepEqual(achados, [campo]);
    assert.equal(pintar(), 0);
  });
});

test("FOCO-75: desiste depois do limite, na hora quando não há erro, e para quando cancelado", () => {
  const campo = h("label", { classes: ["has-error"], visivel: false });
  comQuadros(h("body", {}, campo), (pintar) => {
    const nunca = () => assert.fail("não era para achar");
    quandoAparecer(".has-error", undefined, nunca);
    for (let i = 0; i < QUADROS_ATE_APARECER; i++) assert.equal(pintar(), 1);
    assert.equal(pintar(), 0);
    quandoAparecer(".has-error", undefined, nunca)();
    campo.vis = true;
    assert.equal(pintar(), 0);
  });
  comQuadros(h("body", {}), (pintar) => {
    quandoAparecer(".has-error", undefined, () => assert.fail("não há erro na tela"));
    assert.equal(pintar(), 0);
  });
});
