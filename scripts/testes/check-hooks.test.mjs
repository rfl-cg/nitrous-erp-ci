import assert from "node:assert/strict";
import { test } from "node:test";
import { avaliarObservacao, observacaoManual } from "../check-hooks.mjs";

test("QUAL-27 preserva tipos qualificados, texto multilinha e comentários", () => {
  const fonte = [
    "type T = ReturnType<typeof window.setInterval>;",
    "const texto = `exemplo:",
    "window['setInterval'] e new globalThis.IntersectionObserver(cb)`;",
    "Reflect.construct(Date, []); let io: IntersectionObserver;",
    "/* globalThis['IntersectionObserver'] */",
  ];
  assert.deepEqual(observacaoManual(fonte.join("\n")), []);
});

test("QUAL-27 identifica o alias no código e respeita os donos dos ganchos", () => {
  const fonte = "const t = globalThis['setInterval'];";
  assert.deepEqual(observacaoManual("// exemplo\n" + fonte), [{ linha: 2, trecho: fonte }]);
  assert.deepEqual(avaliarObservacao({
    "apps/web/src/lib/agora.ts": fonte,
    "apps/web/src/lib/secao-visivel.ts": "new window.IntersectionObserver(cb)",
    "apps/web/src/lib/quando-perto.ts": "Reflect.construct(globalThis.IntersectionObserver, [cb])",
  }, {}).erros, []);
});
