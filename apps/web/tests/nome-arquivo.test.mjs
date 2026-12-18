import assert from "node:assert/strict";
import test from "node:test";
import { nomeDoCabecalho } from "../../../packages/api-client/src/nomeArquivo.ts";

const h = (cd) => new Headers(cd === undefined ? {} : { "Content-Disposition": cd });

test("nome simples: lê o filename entre aspas", () => {
  assert.equal(nomeDoCabecalho(h('attachment; filename="boleto.pdf"'), "x"), "boleto.pdf");
});

test("filename* (UTF-8) vence o ASCII e devolve o nome real", () => {
  const cd = `attachment; filename="relat_rio _final_.pdf"; filename*=UTF-8''relat%C3%B3rio%20%22final%22.pdf`;
  assert.equal(nomeDoCabecalho(h(cd), "x"), 'relatório "final".pdf');
});

test("só filename*, sem o ASCII", () => {
  assert.equal(nomeDoCabecalho(h("attachment; filename*=UTF-8''a%C3%A7%C3%A3o.xlsx"), "x"), "ação.xlsx");
});

test("sem cabeçalho ou com escape inválido cai para o padrão ou o ASCII", () => {
  assert.equal(nomeDoCabecalho(h(undefined), "separacao.pdf"), "separacao.pdf");
  assert.equal(nomeDoCabecalho(h("attachment"), "padrao.pdf"), "padrao.pdf");
  assert.equal(nomeDoCabecalho(h(`attachment; filename="a.pdf"; filename*=UTF-8''%E0%A4%A`), "x"), "a.pdf");
});
