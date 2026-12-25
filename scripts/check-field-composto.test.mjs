// Testa o scripts/check-field-composto.mjs com código sintético bom e ruim. Rode: node --test scripts/check-field-composto.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-field-composto.mjs";

const resumo = (src) => achar(src).map((a) => `${a.linha} ${a.tag} ${a.motivo}`);

test("um controle, com ícone, texto e faixa «Tentar de novo» depois dele: o <label> de sempre", () => {
  assert.deepEqual(resumo(`<Field label="Nome"><Input value={n} onChange={(e) => f(e)} /></Field>`), []);
  assert.deepEqual(resumo(`<Field label="Loja">\n  <Select options={o} />\n  <ErroOpcoes q={q} oque="as lojas" />\n</Field>`), []);
  assert.deepEqual(resumo(`import { Percent } from "@phosphor-icons/react";\n<Field label="Comissão"><div className="money"><i><Percent /></i><input value={v} /></div></Field>`), []);
  assert.deepEqual(resumo(`<Field label={<>Valor <small>R$</small></>}>{pode ? <InputDecimal value={v} /> : <Input readOnly value={v} />}</Field>`), []);
  assert.deepEqual(resumo(`<Field label="x" />\n<button>fora</button>`), []);
  assert.deepEqual(resumo(`<Field label="Ativa"><Switch checked={a} onChange={f} label="Ativa" /></Field>`), []);
  assert.deepEqual(resumo(`const x: Array<Item> = [];\n<Field label="x"><Input value={a < b ? "1" : "2"} /></Field>\n// <Field><button /></Field>`), []);
});

test("caso plantado: botão, <label>, composto e componente desconhecido dentro do <label> reprovam, com a linha", () => {
  assert.deepEqual(resumo(`const a = 1;\n<Field label="CNPJ">\n  <Input value={v} />\n  <button type="button">Buscar</button>\n</Field>`), ["4 button composto"]);
  assert.deepEqual(resumo(`<Field label="Cliente"><EntidadeEscolhida tipo="cliente" /></Field>`), ["1 EntidadeEscolhida composto"]);
  assert.deepEqual(resumo(`<Field label="Quando"><label><input type="checkbox" /></label></Field>`), ["1 label composto"]);
  assert.deepEqual(resumo(`<Field label="x"><Coisa /></Field>`), ["1 Coisa composto"]);
  assert.deepEqual(resumo(`<Field label={<>Título <button>?</button></>}><Input value={v} /></Field>`), ["1 button composto"]);
  // a faixa antes do controle seria o primeiro controle do <label>
  assert.deepEqual(resumo(`<Field label="Loja"><ErroOpcoes q={q} /><Select options={o} /></Field>`), ["1 ErroOpcoes composto"]);
  // `como` escrito dentro de um texto ou de uma expressão não vale como a prop
  assert.deepEqual(resumo(`<Field label="diga como= isso" data-x={como="div"}><button /></Field>`), ["1 button composto"]);
});

test("com `como` o conteúdo composto passa, mas o controle precisa de nome próprio", () => {
  assert.deepEqual(resumo(`<Field como="grupo" label="Cliente"><EntidadeEscolhida tipo="cliente" /></Field>`), []);
  assert.deepEqual(resumo(`<Field como="div" label="CNPJ"><Input aria-label="CNPJ" onChange={(e) => f(e)} /><button>Buscar</button></Field>`), []);
  assert.deepEqual(resumo(`<Field como="div" label=" "><label><input type="checkbox" checked={c} /> Somar</label></Field>`), []);
  assert.deepEqual(resumo(`<Field como={modo} label="N"><input id="n" value={v} /></Field>`), []);
  assert.deepEqual(resumo(`<Field como="div" label="IE">\n  <Input value={v} />\n  <label><input type="checkbox" /> Isento</label>\n  <select value={s} />\n</Field>`), ["2 Input sem-nome", "4 select sem-nome"]);
});
