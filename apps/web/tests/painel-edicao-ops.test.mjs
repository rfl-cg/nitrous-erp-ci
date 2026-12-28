import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs"; // ops.ts usa import sem extensão ("../tipos"): o gancho do TEST-89 resolve.

// TEST-104: operações puras do rascunho do layout do painel (painel/edicao/ops.ts). A edição trabalha numa cópia,
// então NENHUMA operação pode mudar o array (nem os itens) recebido: compara-se com um structuredClone tirado antes.
const { adicionar, clonar, moverAntes, moverPasso, mudarOpcoes, mudarTamanho, mudou, remover } = await carregar("painel/edicao/ops.ts");

const item = (uid, tamanho = "M", opcoes = {}) => ({ uid, tipo: `t-${uid}`, tamanho, opcoes });
const base = () => [item("a"), item("b", "S", { periodo: "mes" }), item("c", "L"), item("d")];
const uids = (l) => l.map((i) => i.uid).join("");
const sempre = () => true;

/** Roda `fn` sobre uma lista nova e confere que a entrada não mudou (nem a lista, nem os itens, nem as opções). */
function semMutar(fn) {
  const entrada = base();
  const antes = structuredClone(entrada);
  const itensAntes = entrada.slice();
  const saida = fn(entrada);
  assert.deepEqual(entrada, antes, "o conteúdo da entrada mudou");
  entrada.forEach((x, n) => assert.equal(x, itensAntes[n], `o item ${n} foi trocado de lugar`));
  return saida;
}

test("moverPasso: sobe e desce uma posição", () => {
  assert.equal(uids(semMutar((l) => moverPasso(l, "c", -1, sempre))), "acbd");
  assert.equal(uids(semMutar((l) => moverPasso(l, "b", 1, sempre))), "acbd");
  assert.equal(uids(semMutar((l) => moverPasso(l, "a", 1, sempre))), "bacd");
  assert.equal(uids(semMutar((l) => moverPasso(l, "d", -1, sempre))), "abdc");
});

test("moverPasso: subir o primeiro e descer o último não muda nada (mesma lista)", () => {
  const l = base();
  assert.equal(moverPasso(l, "a", -1, sempre), l);
  assert.equal(moverPasso(l, "d", 1, sempre), l);
  assert.equal(moverPasso(l, "inexistente", 1, sempre), l);
});

test("moverPasso: pula o item não visível (permissão), nos dois sentidos", () => {
  // Só a e d visíveis: b e c (ocultos por permissão) ficam onde estão e o widget salta por cima dos dois.
  const soAeD = (i) => i.uid === "a" || i.uid === "d";
  assert.equal(uids(semMutar((l) => moverPasso(l, "a", 1, soAeD))), "bcda");
  assert.equal(uids(semMutar((l) => moverPasso(l, "d", -1, soAeD))), "dabc");
  // Só o b oculto: c sobe por cima de b e de a (cai no início); a desce por cima de b.
  const semB = (i) => i.uid !== "b";
  assert.equal(uids(semMutar((l) => moverPasso(l, "c", -1, semB))), "cabd");
  assert.equal(uids(semMutar((l) => moverPasso(l, "a", 1, semB))), "bcad");
  // Tudo adiante oculto: não há para onde ir, devolve a mesma lista.
  const l = base();
  assert.equal(moverPasso(l, "c", 1, (i) => i.uid !== "d"), l);
  assert.equal(moverPasso(l, "b", -1, (i) => i.uid !== "a"), l);
});

test("moverAntes: põe antes do alvo, ou no fim com null", () => {
  assert.equal(uids(semMutar((l) => moverAntes(l, "d", "a"))), "dabc");
  assert.equal(uids(semMutar((l) => moverAntes(l, "a", "c"))), "bacd");
  assert.equal(uids(semMutar((l) => moverAntes(l, "a", null))), "bcda", "null manda para o fim");
  assert.equal(uids(semMutar((l) => moverAntes(l, "b", "inexistente"))), "acdb", "alvo desconhecido vai para o fim");
});

test("moverAntes: devolve a mesma lista quando nada muda", () => {
  const l = base();
  assert.equal(moverAntes(l, "b", "b"), l, "antes de si mesmo");
  assert.equal(moverAntes(l, "b", "c"), l, "já está antes de c");
  assert.equal(moverAntes(l, "d", null), l, "o último já está no fim");
  assert.equal(moverAntes(l, "inexistente", "a"), l);
});

test("mudarTamanho e mudarOpcoes: só o item alvo muda, sem mutar a entrada", () => {
  const t = semMutar((l) => mudarTamanho(l, "a", "L"));
  assert.deepEqual(t.map((i) => i.tamanho), ["L", "S", "L", "M"]);
  const o = semMutar((l) => mudarOpcoes(l, "b", { periodo: "ano", loja: "x" }));
  assert.deepEqual(o[1].opcoes, { periodo: "ano", loja: "x" });
  assert.deepEqual(o[0].opcoes, {});
  // `undefined` apaga a chave; as outras ficam.
  const apagou = semMutar((l) => mudarOpcoes(l, "b", { periodo: undefined, loja: "y" }));
  assert.deepEqual(apagou[1].opcoes, { loja: "y" });
  // uid desconhecido: tudo igual, item a item.
  assert.deepEqual(semMutar((l) => mudarOpcoes(l, "zzz", { x: "1" })), base());
});

test("remover: tira só o item do uid e não muta a entrada", () => {
  assert.equal(uids(semMutar((l) => remover(l, "b"))), "acd");
  assert.equal(uids(semMutar((l) => remover(l, "zzz"))), "abcd");
});

test("adicionar: põe no fim com o tamanho padrão, opções vazias e uid novo; não muta a entrada", () => {
  const def = { tipo: "kpi-vendas", tamanho_padrao: "L" };
  const entrada = base();
  const antes = structuredClone(entrada);
  const [lista, novo] = adicionar(entrada, def);
  assert.deepEqual(entrada, antes);
  assert.equal(lista.length, 5);
  assert.equal(lista.at(-1), novo);
  assert.deepEqual({ tipo: novo.tipo, tamanho: novo.tamanho, opcoes: novo.opcoes }, { tipo: "kpi-vendas", tamanho: "L", opcoes: {} });
  assert.match(novo.uid, /^w[0-9a-z]+$/);
  const [, outro] = adicionar(entrada, def);
  assert.notEqual(outro.uid, novo.uid, "uid sorteado a cada widget");
});

test("clonar: cópia funda dos itens e das opções (editar a cópia não toca o original)", () => {
  const original = base();
  const antes = structuredClone(original);
  const copia = clonar(original);
  assert.deepEqual(copia, original);
  assert.notEqual(copia, original);
  copia[1].opcoes.periodo = "ano";
  copia[0].tamanho = "L";
  assert.deepEqual(original, antes);
});

test("mudou: falso para cópia igual, verdadeiro para tamanho, opção, ordem ou quantidade diferentes", () => {
  const a = base();
  assert.equal(mudou(a, clonar(a)), false);
  assert.equal(mudou(a, a), false);
  assert.equal(mudou([], []), false);
  assert.equal(mudou(a, mudarTamanho(a, "c", "S")), true);
  assert.equal(mudou(a, mudarOpcoes(a, "a", { x: "1" })), true);
  assert.equal(mudou(a, moverPasso(a, "b", 1, sempre)), true);
  assert.equal(mudou(a, remover(a, "d")), true);
  assert.equal(mudou(a, adicionar(a, { tipo: "z", tamanho_padrao: "S" })[0]), true);
  // O uid não conta: só tipo, tamanho e opções (uid sorteado não pode acusar «Descartar?»).
  assert.equal(mudou(a, a.map((i) => ({ ...i, uid: i.uid + "x" }))), false);
});
