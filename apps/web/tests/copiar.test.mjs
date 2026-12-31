import assert from "node:assert/strict";
import test from "node:test";
import { copiarTexto } from "../src/lib/copiar.ts";

// Campo de texto falso: registra o que o plano B fez, sem DOM.
// `foco` guarda a ordem dos focus(): o campo temporário e o elemento que tinha o foco antes.
function fakeDoc({ execOk = true, execLanca = false } = {}) {
  const log = { comandos: [], anexados: 0, removidos: 0, valor: null, foco: [] };
  const anterior = { focus() { log.foco.push("anterior"); } };
  const doc = {
    activeElement: anterior,
    body: {
      appendChild() { log.anexados++; },
      removeChild() { log.removidos++; },
    },
    createElement() {
      return {
        style: {},
        setAttribute() {},
        focus() { log.foco.push("campo"); },
        select() {},
        setSelectionRange() {},
        set value(v) { log.valor = v; },
        get value() { return log.valor; },
      };
    },
    execCommand(cmd) {
      log.comandos.push(cmd);
      if (execLanca) throw new Error("sem permissão");
      return execOk;
    },
  };
  return { doc, log };
}

const clipboardOk = () => {
  const chamadas = [];
  return { chamadas, writeText: async (t) => { chamadas.push(t); } };
};
const clipboardFalha = () => ({ writeText: async () => { throw new DOMException("negado", "NotAllowedError"); } });

test("contexto seguro: usa a API assíncrona e não cai no plano B", async () => {
  const clip = clipboardOk();
  const { doc, log } = fakeDoc();
  assert.equal(await copiarTexto("PIX123", { clipboard: clip, seguro: true, doc }), true);
  assert.deepEqual(clip.chamadas, ["PIX123"]);
  assert.deepEqual(log.comandos, []);
  assert.deepEqual(log.foco, [], "sem plano B o foco não é mexido");
});

test("API recusada pelo navegador: cai no execCommand('copy') e devolve sucesso", async () => {
  const { doc, log } = fakeDoc({ execOk: true });
  assert.equal(await copiarTexto("abc", { clipboard: clipboardFalha(), seguro: true, doc }), true);
  assert.deepEqual(log.comandos, ["copy"]);
  assert.equal(log.valor, "abc");
  assert.equal(log.anexados, 1);
  assert.equal(log.removidos, 1, "o campo temporário sai da página");
});

test("plano B devolve o foco ao elemento que o tinha (dentro de modal ou folha)", async () => {
  const { doc, log } = fakeDoc({ execOk: true });
  await copiarTexto("abc", { seguro: false, doc });
  assert.deepEqual(log.foco, ["campo", "anterior"], "o campo recebe o foco e depois o foco volta");
});

test("foco volta mesmo quando o execCommand lança erro", async () => {
  const { doc, log } = fakeDoc({ execLanca: true });
  assert.equal(await copiarTexto("abc", { seguro: false, doc }), false);
  assert.deepEqual(log.foco, ["campo", "anterior"]);
  assert.equal(log.removidos, 1, "o campo temporário também sai quando falha");
});

test("contexto não seguro (HTTP na rede local): não chama a API e usa o plano B", async () => {
  const clip = clipboardOk();
  const { doc, log } = fakeDoc({ execOk: true });
  assert.equal(await copiarTexto("link", { clipboard: clip, seguro: false, doc }), true);
  assert.deepEqual(clip.chamadas, [], "sem contexto seguro a API nem é tentada");
  assert.deepEqual(log.comandos, ["copy"]);
});

test("sem API e sem execCommand que funcione: devolve falha, sem lançar erro", async () => {
  const { doc } = fakeDoc({ execOk: false });
  assert.equal(await copiarTexto("x", { clipboard: clipboardFalha(), seguro: true, doc }), false);
  const { doc: docQueLanca } = fakeDoc({ execLanca: true });
  assert.equal(await copiarTexto("x", { seguro: false, doc: docQueLanca }), false);
  assert.equal(await copiarTexto("x", { seguro: false }), false, "sem documento não há o que fazer");
});
