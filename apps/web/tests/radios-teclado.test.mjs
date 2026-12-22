import assert from "node:assert/strict";
import test from "node:test";
import { radiosTeclado } from "../src/ui/useAbasTeclado.ts";

// A11Y-29: grupo de opção pelo teclado (WAI-ARIA). O estado é lido do DOM, aqui um DOM falso: o grupo devolve as opções
// e cada uma só tem o que a função usa (atributos, `:disabled`, `contains`, `focus`, `click`, `tabIndex`).

function opcao(nome, feito, { marcada = false, desligada = false, soFoco = false, tag = "BUTTON", filho = null } = {}) {
  const atributos = { "aria-checked": String(marcada), ...(soFoco && { "data-so-foco": "" }) };
  const el = {
    nome, tagName: tag, tabIndex: 0,
    getAttribute: (a) => atributos[a] ?? null,
    hasAttribute: (a) => a in atributos,
    matches: (s) => s === ":disabled" && desligada,
    contains: (x) => x === el || (filho !== null && (x === filho || x.de === el)),
    querySelector: () => filho,
    focus: () => feito.push(`foco ${nome}`),
    click: () => feito.push(`clique ${nome}`),
  };
  return el;
}
const grupoDe = (radios) => ({ querySelectorAll: () => radios });

function teclar(radios, alvo, key, { soFoco, ...extra } = {}) {
  const e = { key, target: alvo, currentTarget: grupoDe(radios), prevenido: false, preventDefault() { this.prevenido = true; }, ...extra };
  radiosTeclado(soFoco).onKeyDown(e);
  return e.prevenido;
}

function trio(marcadas = {}) {
  const feito = [];
  const radios = ["a", "b", "c"].map((n) => opcao(n, feito, marcadas[n]));
  return { feito, radios };
}

test("as quatro setas andam com volta, Home e End vão às pontas: foco e clique no destino", () => {
  for (const [tecla, de, para] of [["ArrowRight", 0, "b"], ["ArrowDown", 2, "a"], ["ArrowLeft", 0, "c"], ["ArrowUp", 2, "b"], ["Home", 2, "a"], ["End", 0, "c"]]) {
    const { feito, radios } = trio();
    assert.equal(teclar(radios, radios[de], tecla), true, tecla);
    assert.deepEqual(feito, [`foco ${para}`, `clique ${para}`], tecla);
  }
});

test("opção desligada é pulada", () => {
  const { feito, radios } = trio({ b: { desligada: true } });
  teclar(radios, radios[0], "ArrowRight");
  teclar(radios, radios[2], "ArrowLeft");
  assert.deepEqual(feito, ["foco c", "clique c", "foco a", "clique a"]);
});

test("outra tecla, modificador ou foco fora das opções (campo de data dentro do grupo): nada", () => {
  const { feito, radios } = trio();
  for (const tecla of ["Enter", " ", "Tab", "a"]) assert.equal(teclar(radios, radios[0], tecla), false);
  for (const mod of ["altKey", "ctrlKey", "metaKey", "shiftKey"]) assert.equal(teclar(radios, radios[0], "ArrowRight", { [mod]: true }), false);
  assert.equal(teclar(radios, {}, "ArrowRight"), false);
  assert.deepEqual(feito, []);
});

test("grupo ou opção que age: a seta só leva o foco; e a opção já marcada não é clicada de novo", () => {
  const acao = trio();
  teclar(acao.radios, acao.radios[0], "ArrowRight", { soFoco: true });
  assert.deepEqual(acao.feito, ["foco b"]);
  const uma = trio({ b: { soFoco: true } });
  teclar(uma.radios, uma.radios[0], "ArrowRight");
  teclar(uma.radios, uma.radios[1], "ArrowRight");
  assert.deepEqual(uma.feito, ["foco b", "foco c", "clique c"]);
  const volta = trio({ a: { marcada: true } });
  teclar(volta.radios, volta.radios[1], "ArrowLeft");
  assert.deepEqual(volta.feito, ["foco a"]);
});

test("opção em linha com dois botões (vozes): o teclado usa o primeiro, também com o foco no segundo", () => {
  const feito = [];
  const escolher = { matches: () => false, tabIndex: 0, focus: () => feito.push("foco escolher"), click: () => feito.push("clique escolher") };
  const linha = opcao("linha", feito, { tag: "DIV", filho: escolher });
  const outra = opcao("outra", feito);
  teclar([outra, linha], outra, "ArrowDown");
  const ouvir = { de: linha };
  teclar([outra, linha], ouvir, "ArrowDown");
  assert.deepEqual(feito, ["foco escolher", "clique escolher", "foco outra", "clique outra"]);
});

const tabs = (radios) => {
  radiosTeclado().ref(grupoDe(radios));
  return radios.map((r) => r.tabIndex);
};

test("só a marcada fica no Tab; sem marcada, a primeira ligada", () => {
  assert.deepEqual(tabs(trio({ b: { marcada: true } }).radios), [-1, 0, -1]);
  assert.deepEqual(tabs(trio().radios), [0, -1, -1]);
  assert.deepEqual(tabs(trio({ a: { desligada: true } }).radios), [-1, 0, -1]);
  assert.deepEqual(tabs(trio({ a: { marcada: true, desligada: true } }).radios), [-1, 0, -1]);
  assert.doesNotThrow(() => radiosTeclado().ref(null));
  // função nova a cada chamada: o React a executa de novo a cada atualização do grupo
  assert.notEqual(radiosTeclado().ref, radiosTeclado().ref);
});
