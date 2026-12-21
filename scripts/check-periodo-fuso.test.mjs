import assert from "node:assert/strict";
import test from "node:test";
import { analisar } from "./check-periodo-fuso.mjs";

test("pega o período inicial pelo fuso do aparelho", () => {
  assert.equal(analisar("const [periodo, setPeriodo] = useState<Periodo>(mesDe(new Date()));").length, 1);
  assert.equal(analisar("useState(() => mesDe(new Date( )))").length, 1);
  assert.equal(analisar("setPeriodo(mesDe(new Date(Date.now())))").length, 1);
});
test("não pega o mês de um registro nem o período do dia de Brasília", () => {
  assert.equal(analisar("onVer(mesDe(ult))", "apps/web/src/pages/estoque/comum.tsx").length, 0);
  assert.equal(analisar("useState<Periodo>(periodoDoMes())").length, 0);
  assert.equal(analisar("mesDe(new Date(a, m - 1, 1))", "apps/web/src/lib/datas.ts").length, 0);
  assert.equal(analisar("// mesDe(new Date()) era o defeito").length, 0);
});
test("aceita // periodo-fuso:ok com motivo, na linha ou na anterior", () => {
  assert.equal(analisar("mesDe(new Date()); // periodo-fuso:ok relógio do aparelho de propósito").length, 0);
  assert.equal(analisar("// periodo-fuso:ok motivo\nmesDe(new Date());").length, 0);
  assert.equal(analisar("// periodo-fuso:ok\nmesDe(new Date());").length, 1, "sem motivo não vale");
});
test("`mesDe(` com variável também reprova fora dos arquivos liberados", () => {
  assert.equal(analisar("const agora = new Date();\nsetPeriodo(mesDe(agora));", "apps/web/src/pages/vendas/Lista.tsx").length, 1);
  assert.equal(analisar("onVer(mesDe(ult))", "apps/web/src/pages/estoque/comum.tsx").length, 0);
  assert.equal(analisar("export function mesDe(d: Date): Periodo {", "apps/web/src/lib/datas.ts").length, 0);
  assert.equal(analisar("mesDe(new Date())", "apps/web/src/lib/datas.ts").length, 1, "a cópia reprova até nos liberados");
});
