// Testa o scripts/check-validacao-duplicada.mjs com código sintético bom e ruim. Rode: node --test scripts/check-validacao-duplicada.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-validacao-duplicada.mjs";

test("código bom passa: usa o helper, comenta ou só formata", () => {
  assert.deepEqual(analisar(`if (!emailValido(para)) return;`), []);
  assert.deepEqual(analisar(`const ok = dataIsoValida(dia);`), []);
  assert.deepEqual(analisar(`// const emailOk = (s) => /^[^\\s@]+@[^\\s@]+$/.test(s);\nconst a = 1;`), []);
  assert.deepEqual(analisar(`const t = "use /^\\d{4}-\\d{2}-\\d{2}$/.test(x) no lugar";`), []);
  assert.deepEqual(analisar(`const m = /^(\\d{4})-(\\d{2})$/.test(mes);`), []); // mês AAAA-MM não é o dia
  assert.deepEqual(analisar(`const RE = /[\\w.+-]+@[\\w-]+\\.[\\w.-]+/;\nif (RE.test(t)) return "e-mail";`), []); // detector em texto livre, em constante
  assert.deepEqual(analisar(`const x = s.includes(",");`), []);
});

test("e-mail à mão reprova, com a linha certa e as três formas antigas", () => {
  const a = analisar(`const a = 1;\nconst emailOk = (s: string) => /^[^\\s@]+@[^\\s@]+\\.[^\\s@]+$/.test(s.trim());`);
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(a[0].tipo, "e-mail");
  assert.equal(analisar(`const emailOk = (s: string) => /^[^\\s@,;]+@[^\\s@,;.]+(\\.[^\\s@,;.]+)+$/.test(s.trim());`).length, 1);
  assert.equal(analisar(`disabled={enviando || !valor.includes("@")}`).length, 1);
  assert.equal(analisar(`if (s.indexOf('@') < 0) return false;`).length, 1);
  assert.equal(analisar(`return /.+@.+/i .test(x);`).length, 1);
});

test("data AAAA-MM-DD à mão reprova", () => {
  const a = analisar(`const pronto = !!vend && /^\\d{4}-\\d{2}-\\d{2}$/.test(dia);`);
  assert.equal(a.length, 1);
  assert.equal(a[0].tipo, "data");
  assert.equal(analisar(`const dataBR = (s: string) => (/^\\d{4}-\\d{2}-\\d{2}$/.test(s) ? fmtDiaISO(s) : s);`).length, 1);
  assert.equal(analisar(`if (/^[0-9]{4}-[0-9]{2}-[0-9]{2}$/.test(v)) ok();`).length, 1);
});
