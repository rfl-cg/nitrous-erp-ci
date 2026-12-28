// EMAIL-63: a captura de «Reportar problema» desenha só retângulos. Com a senha mostrada (o campo vira `type="text"`), ela
// continua sem ler valor, texto ou atributo de nada da tela.
import assert from "node:assert/strict";
import { test } from "node:test";
import { capturaMascarada } from "../src/lib/observabilidade/captura.ts";

test("a captura não lê o que está escrito em campo nenhum, nem escreve texto na imagem", () => {
  const desenhado = [];
  const campo = new Proxy({ getBoundingClientRect: () => ({ x: 10, y: 10, width: 200, height: 40, bottom: 50, right: 210 }) }, {
    get(alvo, nome) {
      assert.equal(nome, "getBoundingClientRect", `a captura leu «${String(nome)}» de um campo`);
      return alvo[nome];
    },
  });
  const ctx = new Proxy({}, { get: (_, nome) => (...args) => desenhado.push([nome, args]), set: () => true });
  globalThis.innerWidth = 390;
  globalThis.innerHeight = 844;
  globalThis.getComputedStyle = () => ({ visibility: "visible", getPropertyValue: () => "#000" });
  globalThis.document = {
    documentElement: {},
    createElement: () => ({ getContext: () => ctx, toDataURL: () => "data:image/png;base64,AAAA" }),
    querySelectorAll: () => [campo],
  };
  assert.equal(capturaMascarada(), "AAAA");
  assert.ok(desenhado.some(([nome]) => nome === "fillRect"));
  assert.deepEqual([...new Set(desenhado.map(([nome]) => nome))].sort(), ["fillRect", "scale"]);
});
