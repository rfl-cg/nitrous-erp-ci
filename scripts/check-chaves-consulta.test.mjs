// Rode: node --test scripts/check-chaves-consulta.test.mjs
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { chavesDe, orfas, verificar } from "./check-chaves-consulta.mjs";

const chaves = (fonte) => chavesDe(fonte).invalidacoes.map((i) => i.chave);
const orfasDe = (...fontes) => Object.values(orfas(Object.fromEntries(fontes.map((f, i) => [`a${i}.tsx`, f])))).flat();

test("chavesDe: lê a 1.ª chave de invalidateQueries, refetchQueries e removeQueries", () => {
  assert.deepEqual(chaves(`qc.invalidateQueries({ queryKey: ["a", id] });`), ["a"]);
  assert.deepEqual(chaves(`await qc.refetchQueries({ queryKey: ['b'] });`), ["b"]);
  assert.deepEqual(chaves(`qc.removeQueries({ queryKey: ["c"], exact: true });`), ["c"]);
  assert.deepEqual(chaves(`qc.invalidateQueries({\n  queryKey: ["d"],\n});`), ["d"]);
});

test("chavesDe: chave por variável e invalidar tudo não são conferidas", () => {
  assert.deepEqual(chaves(`qc.invalidateQueries({ queryKey: [rota] }); qc.invalidateQueries({ queryKey: chave }); qc.invalidateQueries();`), []);
  assert.deepEqual(chaves("qc.invalidateQueries({ queryKey: [`x-${alvo}`] });"), []);
  assert.deepEqual(chaves(`qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "me" });`), []);
});

test("chavesDe: laço sobre lista literal na mesma linha confere cada chave", () => {
  assert.deepEqual(chaves(`for (const k of ["a", "b"]) qc.invalidateQueries({ queryKey: [k] });`), ["a", "b"]);
  assert.deepEqual(chaves(`["a", "b"].forEach((k) => qc.invalidateQueries({ queryKey: [k] }));`), ["a", "b"]);
});

test("chavesDe: comentário não conta", () => {
  assert.deepEqual(chaves(`// qc.invalidateQueries({ queryKey: ["velha"] });\n/* qc.invalidateQueries({ queryKey: ["velha2"] }) */`), []);
});

test("orfas: chave certa (queryKey, useListaPaginada, setQueryData, constante e fábrica) não reprova", () => {
  const consultas = `
    useQuery({ queryKey: ["a", id], queryFn });
    useListaPaginada(["b", busca], buscar);
    qc.setQueryData(["c", id], dado);
    export const QK_CENTROS = ["centros-custo"] as const;
    const chaveFicha = (id: string) => ["ficha", id] as const;
    const chaveLista: QueryKey = ["lista"];`;
  const uso = `
    qc.invalidateQueries({ queryKey: ["a"] });
    qc.invalidateQueries({ queryKey: ["b"] });
    qc.invalidateQueries({ queryKey: ["c"] });
    qc.invalidateQueries({ queryKey: ["centros-custo"] });
    qc.invalidateQueries({ queryKey: ["ficha"] });
    qc.invalidateQueries({ queryKey: ["lista"] });`;
  assert.deepEqual(orfasDe(consultas, uso), []);
});

test("orfas: chave órfã (nome errado, consulta que mudou de nome) reprova com arquivo e linha", () => {
  const r = orfas({
    "x.tsx": `useQuery({ queryKey: ["embalagens", id] });`,
    "y.tsx": `ok();\nqc.invalidateQueries({ queryKey: ["embalagens-lista"] });`,
  });
  assert.deepEqual(r, { "y.tsx": [`y.tsx:2 "embalagens-lista"`] });
});

test("orfas: a própria invalidação e uma lista qualquer de textos não contam como consulta", () => {
  assert.deepEqual(orfasDe(`qc.invalidateQueries({ queryKey: ["x"] });`), [`a0.tsx:1 "x"`]);
  assert.deepEqual(orfasDe(`const rotas = ["x", "y"];`, `qc.invalidateQueries({ queryKey: ["x"] });`), [`a1.tsx:1 "x"`]);
});

test("orfas: chave por variável só passa com `// chave-dinamica: <onde>` na linha ou na de cima", () => {
  assert.deepEqual(orfasDe(`qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista"] em Lancamentos.tsx`), []);
  assert.deepEqual(orfasDe(`// chave-dinamica: [tipo, "lista"] em Lancamentos.tsx\nqc.invalidateQueries({ queryKey: ["pagar"] });`), []);
  assert.deepEqual(orfasDe(`qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica:`), [`a0.tsx:1 "pagar"`]);
  assert.deepEqual(orfasDe(`// chave-dinamica: x\nok();\nqc.invalidateQueries({ queryKey: ["pagar"] });`), [`a0.tsx:3 "pagar"`]);
  // marcador de chamada multilinha: na linha da chamada ou na de cima
  assert.deepEqual(orfasDe(`// chave-dinamica: [tipo, "lista"] em Lancamentos.tsx\nqc.invalidateQueries({\n  queryKey: ["pagar"],\n});`), []);
});

test("orfas: o laço sobre lista literal reprova só a chave sem consulta", () => {
  assert.deepEqual(
    orfasDe(`useQuery({ queryKey: ["a"] }); useQuery({ queryKey: ["c"] });`, `for (const k of ["a", "b", "c"]) qc.invalidateQueries({ queryKey: [k] });`),
    [`a1.tsx:1 "b"`],
  );
});

function raizCom(arquivos, teto) {
  const raiz = mkdtempSync(join(tmpdir(), "chaves-consulta-"));
  mkdirSync(join(raiz, "scripts"), { recursive: true });
  if (teto) writeFileSync(join(raiz, "scripts", "check-chaves-consulta.teto.json"), JSON.stringify(teto));
  for (const [rel, src] of Object.entries(arquivos)) {
    const p = join(raiz, "apps/web/src", rel);
    mkdirSync(join(p, ".."), { recursive: true });
    writeFileSync(p, src);
  }
  return raiz;
}

test("verificar: chave órfã reprova; consulta em outro arquivo e teste (.test.) ficam de fora", () => {
  const raiz = raizCom({
    "pages/A.tsx": `useQuery({ queryKey: ["a"] });\nqc.invalidateQueries({ queryKey: ["a"] });\nqc.invalidateQueries({ queryKey: ["orfa"] });`,
    "pages/B.tsx": `qc.invalidateQueries({ queryKey: ["a"] });`,
    "pages/A.test.tsx": `qc.invalidateQueries({ queryKey: ["so-no-teste"] });`,
  });
  const r = verificar(raiz);
  assert.equal(r.total, 1);
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/A\.tsx:3 "orfa"/);
});

test("verificar: o teto libera até `max` e avisa quando dá para baixar", () => {
  const fonte = `qc.invalidateQueries({ queryKey: ["orfa"] });`;
  const teto = { "apps/web/src/pages/A.tsx": { max: 1, motivo: "x" } };
  assert.deepEqual(verificar(raizCom({ "pages/A.tsx": fonte }, teto)).erros, []);
  const baixo = verificar(raizCom({ "pages/A.tsx": "ok();" }, teto));
  assert.deepEqual(baixo.erros, []);
  assert.equal(baixo.avisos.length, 1);
});

test("verificar: a árvore real do web não tem chave órfã (teto zero)", () => {
  const r = verificar(join(import.meta.dirname, ".."));
  assert.deepEqual(r.erros, []);
  assert.equal(r.total, 0);
});
