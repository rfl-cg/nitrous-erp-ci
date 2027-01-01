// Rode: node --test scripts/check-corpo-lista.test.mjs
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { achar, pastaDe, verificar } from "./check-corpo-lista.mjs";

const MULTI = `{lista.isLoading ? (
  <Spinner />
) : estadoDaLista(lista, false) === "erro" ? (
  <ErroCarregar q={lista} oque="os boletos" />
) : itens.length === 0 ? (
  <Empty title="x" />
) : (
  <T />
)}`;
const UMA = `{q.isLoading ? <Spinner /> : estadoDaLista(q, false) === "erro" ? <ErroCarregar q={q} oque={\`a lista de \${t}\`} /> : itens.length === 0 ? <p /> : <T />}`;

test("achar: pega a escada em várias linhas e numa linha só (com e sem parênteses)", () => {
  assert.deepEqual(achar(`x\n${MULTI}`), [2]);
  assert.deepEqual(achar(UMA), [1]);
  assert.deepEqual(achar(`${MULTI}\n${UMA}`), [1, 10]);
  assert.deepEqual(achar(`{arquivos.isLoading ? (<Spinner />) : estadoDaLista(arquivos, true) === "erro" ? (<ErroCarregar q={arquivos} oque="x" />) : <T />}`), [1]);
});

test("achar: ignora comentário, o uso de CorpoDaLista e escadas com consultas diferentes ou outro degrau", () => {
  assert.deepEqual(achar(`// ${UMA}`), []);
  assert.deepEqual(achar(`<CorpoDaLista q={lista} oque="os boletos" vazio={itens.length === 0 ? <Empty title="x" /> : null}><T /></CorpoDaLista>`), []);
  assert.deepEqual(achar(`{a.isLoading ? <Spinner /> : estadoDaLista(b, false) === "erro" ? <ErroCarregar q={b} oque="x" /> : <T />}`), []);
  assert.deepEqual(achar(`{a.isLoading ? <Spinner /> : a.isError ? <Empty title="x" /> : <T />}`), []);
});

test("pastaDe: pasta de pages, raiz ou fora de pages", () => {
  assert.equal(pastaDe("apps/web/src/pages/estoque/Lotes.tsx"), "estoque");
  assert.equal(pastaDe("apps/web/src/pages/fiscal/nfse/Atividades.tsx"), "fiscal");
  assert.equal(pastaDe("apps/web/src/pages/Home.tsx"), "(raiz)");
  assert.equal(pastaDe("apps/web/src/ui/Outra.tsx"), "(fora de pages)");
});

test("achar: pega isPending, Spinner com propriedades, ErroCarregar com atributos extras e estadoDaLista com argumento composto", () => {
  assert.deepEqual(achar(`{h.isPending ? <Spinner /> : estadoDaLista(h, false) === "erro" ? <ErroCarregar q={h} oque="x" /> : <T />}`), [1]);
  assert.deepEqual(achar(`{q.isLoading ? <Spinner label="Carregando" /> : estadoDaLista(q, false) === "erro" ? <ErroCarregar q={q} oque="x" /> : <T />}`), [1]);
  assert.deepEqual(achar(`{q.isLoading ? <Spinner /> : estadoDaLista(q, itens.length === 0) === "erro" ? <ErroCarregar q={q} oque="x" /> : <T />}`), [1]);
  assert.deepEqual(achar(`{q.isLoading ? <Spinner /> : estadoDaLista(q, !q.data?.items.length) === "erro" ? <ErroCarregar oque={\`a lista de \${t.map((x) => x)}\`} q={q} /> : <T />}`), [1]);
  assert.deepEqual(achar(`{q.isLoading ? <Spinner /> : estadoDaLista(q, false) === "erro" ? (\n<ErroCarregar\n q={q}\n oque="x"\n/>\n) : <T />}`), [1]);
  assert.deepEqual(achar(`{q.isPending ? <Spinner /> : q.isError ? <ErroCarregar q={q} oque="x" /> : <T />}`), [1]);
});

test("achar: o marcador `// corpo-lista:ok <motivo>` na linha de cima libera a escada; sem motivo não libera", () => {
  assert.deepEqual(achar(`// corpo-lista:ok quinto degrau «sem permissão»\n${UMA}`), []);
  assert.deepEqual(achar(`// corpo-lista:ok\n${UMA}`), [2]);
  assert.deepEqual(achar(`// corpo-lista:ok motivo\nx\n${UMA}`), [3]);
});

test("achar: não confunde com o erro solto, nem com detalhe (erroDoDetalhe) ou outro nó de espera", () => {
  assert.deepEqual(achar(`{estadoDaLista(q, false) === "erro" && <ErroCarregar q={q} oque="x" />}`), []);
  assert.deepEqual(achar(`{det.isLoading ? <Spinner /> : erroDoDetalhe(det) ? <ErroCarregar q={det} oque="a conversa" /> : <T />}`), []);
  assert.deepEqual(achar(`{q.isLoading ? <Skeleton /> : estadoDaLista(q, false) === "erro" ? <ErroCarregar q={q} oque="x" /> : <T />}`), []);
});

test("verificar: sem teto, qualquer escada reprova (em pages ou fora); marcador libera; teste não conta", () => {
  const raiz = mkdtempSync(join(tmpdir(), "corpo-lista-"));
  const pages = join(raiz, "apps/web/src/pages/estoque");
  mkdirSync(pages, { recursive: true });
  mkdirSync(join(raiz, "apps/web/src/ui"), { recursive: true });
  writeFileSync(join(pages, "A.tsx"), `export const A = () => (${UMA});\n`);
  writeFileSync(join(pages, "B.tsx"), `export const B = () => (\n${MULTI}\n);\n`);
  writeFileSync(join(pages, "C.test.tsx"), `const x = ${UMA};\n`); // teste não conta
  writeFileSync(join(pages, "D.tsx"), `// corpo-lista:ok quinto degrau\nexport const D = () => (${UMA});\n`);
  writeFileSync(join(raiz, "apps/web/src/ui/Outra.tsx"), `export const O = () => (${UMA});\n`);
  const r = verificar(raiz);
  assert.equal(r.total, 3);
  assert.equal(r.erros.length, 2);
  assert.match(r.erros.join("\n"), /estoque: 2 escada\(s\)/);
  assert.match(r.erros.join("\n"), /\(fora de pages\): 1 escada/);
  const limpa = mkdtempSync(join(tmpdir(), "corpo-lista-limpa-"));
  mkdirSync(join(limpa, "apps/web/src"), { recursive: true });
  assert.deepEqual(verificar(limpa).erros, []);
});
