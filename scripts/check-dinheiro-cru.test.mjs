// Testa o scripts/check-dinheiro-cru.mjs com código sintético bom e ruim. Rode: node --test scripts/check-dinheiro-cru.test.mjs
// O formato que as telas passam a mostrar («36.00» -> «R$ 36,00») é provado em apps/web/tests/dinheiro-cru.test.mjs.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { analisar, verificar } from "./check-dinheiro-cru.mjs";

test("dinheiro cru depois de «R$ » reprova: JSX, template, ?. e colchetes", () => {
  assert.equal(analisar(`<small>débitos R$ {apuracao.icms_debitos}</small>`).length, 1);
  assert.equal(analisar("const t = f.limite_credito ? `R$ ${f.limite_credito}` : \"\";").length, 1);
  assert.equal(analisar(`<li>{item.nome} · R$ {item.preco}</li>`).length, 1);
  assert.equal(analisar(`<b>R$ {item?.preco}</b>`).length, 1);
  assert.equal(analisar(`<b>R$ {ap["pis_credito"]}</b>`).length, 1);
  assert.equal(analisar("const t = `R$ ${a.b.c}`;").length, 1);
  assert.equal(analisar(`<small>R$ {x.a} · R$ {x.b}</small>`).length, 1, "conta por linha");
});

test("a linha certa e o trecho vêm no achado", () => {
  const a = analisar(`const a = 1;\nconst t = <small>R$ {apuracao.icms}</small>;`);
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.match(a[0].trecho, /apuracao\.icms/);
});

test("R$ com virgula() reprova: troca o ponto e perde o milhar", () => {
  assert.equal(analisar("const t = `R$ ${virgula(valorRef)}`;").length, 1);
  assert.equal(analisar(`<b>R$ {virgula(p.valor)}</b>`).length, 1);
});

test("embrulho que não formata reprova: String(), Number(), .toFixed(), .toString() e concatenação (UX-35, lote 47)", () => {
  assert.equal(analisar("const t = g.total ? ` · débitos R$ ${String(g.resumo.total_debitos)}` : \"\";").length, 1);
  assert.equal(analisar(`<b>R$ {String(g.resumo.total_debitos)}</b>`).length, 1);
  assert.equal(analisar(`<b>R$ {Number(a.total)}</b>`).length, 1);
  assert.equal(analisar(`<b>R$ {parseFloat(a.total)}</b>`).length, 1);
  assert.equal(analisar(`<b>R$ {Number(a.total).toFixed(2)}</b>`).length, 1);
  assert.equal(analisar("const t = `R$ ${a.total.toFixed(2)}`;").length, 1);
  assert.equal(analisar("const t = `R$ ${a.total.toString()}`;").length, 1);
  assert.equal(analisar(`const t = "R$ " + a.total;`).length, 1);
  assert.equal(analisar(`const t = 'R$ ' + x;`).length, 1);
  assert.deepEqual(analisar(`const t = "R$ " + n2(a.total);`), [], "concatenação com formatador passa");
  assert.deepEqual(analisar(`const t = "R$ " + brl(a.total);`), []);
  assert.deepEqual(analisar(`<b>R$ {n2(Number(a.total))}</b>`), [], "o formatador por fora passa");
});

test("com função passa: brl, mv, fmt, n2, numeroCasas; e o valor sem «R$ » na frente", () => {
  assert.deepEqual(analisar(`<b>{brl(x)}</b> <b>{brl(a.total)}</b>`), []);
  assert.deepEqual(analisar(`<b>R$ {mv(x)}</b> <b>R$ {fmt(d.totais.tributos)}</b>`), []);
  assert.deepEqual(analisar("const t = `R$ ${n2(f.limite_credito)}`;"), []);
  assert.deepEqual(analisar("const t = `R$ ${numeroCasas(parseNum(v.total), 2)}`;"), []);
  assert.deepEqual(analisar("const t = `R$ ${numeroEntre(parseNum(l.custo_unit) / l.emb.fator, 2, 4)}`;"), []);
  assert.deepEqual(analisar(`<b>R$ {total}</b>`), [], "identificador solto é variável local já formatada");
  assert.deepEqual(analisar(`<small>{apuracao.guia} R$</small> <b>{a.b}</b>`), []);
});

test("comentário e texto fora de JSX ou template não contam", () => {
  assert.deepEqual(analisar(`// <small>R$ {apuracao.icms}</small>\nconst a = 1;`), []);
  assert.deepEqual(analisar(`/* R$ \${f.limite} */\nconst a = 1;`), []);
  assert.deepEqual(analisar(`const t = "R$ x.y";`), []);
});

function raizFalsa(arquivos) {
  const raiz = mkdtempSync(join(tmpdir(), "dinheiro-cru-"));
  for (const [rel, conteudo] of Object.entries(arquivos)) {
    mkdirSync(dirname(join(raiz, rel)), { recursive: true });
    writeFileSync(join(raiz, rel), conteudo);
  }
  return raiz;
}

test("verificar: tela com dinheiro cru reprova; teste e tela boa passam; exceção com motivo no teto vale", () => {
  const raiz = raizFalsa({
    "apps/web/src/pages/A.tsx": `export const A = () => <small>R$ {apuracao.icms}</small>;`,
    "apps/web/src/pages/B.tsx": `export const B = () => <small>{brl(apuracao.icms)}</small>;`,
    "apps/web/src/pages/A.test.tsx": `export const T = () => <small>R$ {apuracao.icms}</small>;`,
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/A\.tsx:1/);
  const ok = verificar(raiz, { "apps/web/src/pages/A.tsx": { max: 1, motivo: "valor já formatado pelo servidor" } });
  assert.deepEqual(ok.erros, []);
  const sobra = verificar(raiz, { "apps/web/src/pages/B.tsx": { max: 1, motivo: "x" }, "apps/web/src/pages/A.tsx": { max: 1, motivo: "y" } });
  assert.equal(sobra.avisos.length, 1);
});
