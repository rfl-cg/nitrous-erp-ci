// Testa o scripts/check-tabela-nome.mjs com código sintético. Rode: node --test scripts/check-tabela-nome.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { tabelasSemNome, verificar } from "./check-tabela-nome.mjs";

const linhas = (fonte) => tabelasSemNome(fonte).map((t) => t.linha);

test("tabela com aria-label, aria-labelledby ou caption tem nome", () => {
  assert.deepEqual(linhas(`<table aria-label="Clientes"><tbody /></table>`), []);
  assert.deepEqual(linhas(`<table className="t" aria-label={titulo}><tbody /></table>`), []);
  assert.deepEqual(linhas(`<table aria-labelledby="h-clientes"><tbody /></table>`), []);
  assert.deepEqual(linhas(`<table>\n  <caption>Clientes</caption>\n  <tbody /></table>`), []);
});

test("tabela filha direta de TabelaResponsiva com rotulo tem nome", () => {
  assert.deepEqual(linhas(`<TabelaResponsiva rotulo="Clientes" className="table-wrap"><table><tbody /></table></TabelaResponsiva>`), []);
  assert.deepEqual(linhas(`<TabelaResponsiva\n  rotulo={cfg.titulo}\n  colunas={[{ id: "a", label: "A", prioridade: 1 }]}\n>\n  <table data-testid="x"><tbody /></table>\n</TabelaResponsiva>`), []);
  assert.deepEqual(linhas(`<TabelaResponsiva colunas={a > b ? c : d} rotulo="Notas"><table /></TabelaResponsiva>`), []);
});

test("tabela crua, ou TabelaResponsiva sem rotulo, reprova com a linha certa", () => {
  assert.deepEqual(linhas(`const a = 1;\n<table><tbody /></table>`), [2]);
  assert.deepEqual(linhas(`<table className="itab"></table>`), [1]);
  assert.deepEqual(linhas(`<TabelaResponsiva className="table-wrap"><table><tbody /></table></TabelaResponsiva>`), [1]);
  assert.deepEqual(linhas(`<table aria-label="">x</table>`), [1]);
  assert.deepEqual(linhas(`<table>\n<thead />\n<tbody />\n</table>\n<table aria-label="B" />\n<table />`), [1, 6]);
});

test("o rotulo de outra TabelaResponsiva, ou de uma que não é o pai direto, não vale", () => {
  assert.deepEqual(linhas(`<TabelaResponsiva rotulo="A"><table aria-label="A" /></TabelaResponsiva>\n<div><table /></div>`), [2]);
  assert.deepEqual(linhas(`<TabelaResponsiva rotulo="A"><div><table /></div></TabelaResponsiva>`), [1]);
});

test("comentário e texto entre aspas não contam, e <tablet> não é <table>", () => {
  assert.deepEqual(linhas(`// <table />\nconst a = 1;`), []);
  assert.deepEqual(linhas(`/* <table></table> */ const a = 1;`), []);
  assert.deepEqual(linhas(`const a = "<table>";`), []);
  assert.deepEqual(linhas(`<tablet />`), []);
});

test("teto por arquivo: acima reprova, abaixo e sumido avisam, arquivo fora do teto reprova", () => {
  const raiz = mkdtempSync(join(tmpdir(), "tabela-nome-"));
  const pasta = join(raiz, "apps", "web", "src", "pages");
  mkdirSync(pasta, { recursive: true });
  const tela = "apps/web/src/pages/Tela.tsx";
  writeFileSync(join(pasta, "Tela.tsx"), `<table />\n<table />\n<table aria-label="Ok" />`);
  writeFileSync(join(pasta, "Tela.test.tsx"), `<table />`);
  const ok = verificar(raiz, { [tela]: { max: 2, motivo: "x" } });
  assert.deepEqual(ok.erros, []);
  assert.deepEqual(ok.avisos, []);
  assert.equal(ok.total, 2);
  const acima = verificar(raiz, { [tela]: { max: 1, motivo: "x" } });
  assert.equal(acima.erros.length, 1);
  assert.match(acima.erros[0], /2 <table> sem nome acessível, o teto é 1/);
  const fora = verificar(raiz, {});
  assert.equal(fora.erros.length, 1);
  assert.match(fora.erros[0], /Tela\.tsx:1 /);
  const abaixo = verificar(raiz, { [tela]: { max: 3, motivo: "x" } });
  assert.deepEqual(abaixo.erros, []);
  assert.equal(abaixo.avisos.length, 1);
  const sumiu = verificar(raiz, { [tela]: { max: 2, motivo: "x" }, "apps/web/src/lib/ok.ts": { max: 1, motivo: "x" } });
  assert.match(sumiu.avisos[0], /ok\.ts: nenhuma/);
});
