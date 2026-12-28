// Testa o scripts/check-decisao-texto.mjs com código sintético bom e ruim. Rode: node --test scripts/check-decisao-texto.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { analisar, verificar } from "./check-decisao-texto.mjs";

const formas = (src) => analisar(src).map((a) => a.forma);

test("decidir pelo código da regra passa (ehProblema, e.codigo, nome do campo)", () => {
  assert.deepEqual(formas(`if (ehProblema(e, "limite-credito")) setPedeLimite(true);`), []);
  assert.deepEqual(formas(`const pede = codigos.some((c) => CODIGOS_DE_GERENTE.includes(c));`), []);
  assert.deepEqual(formas(`const pede = !!erros.codigo_gerente || !!erros.cliente_bloqueado;`), []);
  assert.deepEqual(formas(`if (e.codigo === "limite-credito") x();`), []);
});

test("só mostrar a mensagem passa", () => {
  assert.deepEqual(formas(`toast(e.message, "erro"); setErro(e.message);`), []);
  assert.deepEqual(formas(`setErroSalvar(Object.keys(e.fields).length ? (Object.values(e.fields)[0] as string) : e.message);`), []);
  assert.deepEqual(formas(`const texto = Object.values(erros).join(" ");`), []);
});

test("texto e comentário não contam", () => {
  assert.deepEqual(formas(`const ajuda = "use e.message.includes('x') para ver";`), []);
  assert.deepEqual(formas("const ajuda = `e.message.includes(${x})`;"), []);
  assert.deepEqual(formas(`// if (e.message.includes("limite de crédito")) x();\nconst a = 1;`), []);
  assert.deepEqual(formas(`/* Object.values(erros).some((m) => m.includes("gerente")) */ const a = 1;`), []);
});

test("<erro>.message.includes e companhia reprovam", () => {
  for (const m of ["includes", "startsWith", "endsWith", "match", "search", "test"]) {
    assert.deepEqual(formas(`if (e.message.${m}("limite de crédito")) setPedeLimite(true);`), ["message"], m);
  }
  assert.deepEqual(formas(`if (err.message.toLowerCase().includes("gerente")) x();`), ["message"]);
  assert.deepEqual(formas(`if (e?.message?.includes("x")) x();`), ["message"]);
  assert.deepEqual(formas(`if (x.problem.detail && e.message.trim().normalize("NFD").startsWith("x")) x();`), ["message"]);
});

test("regex testada na mensagem reprova", () => {
  assert.deepEqual(formas(`if (/limite/.test(e.message)) x();`), ["regex-na-message"]);
  assert.deepEqual(formas(`const ok = MSG.exec(erro.message);`), ["regex-na-message"]);
});

test("procurar frase entre as mensagens dos campos reprova", () => {
  assert.deepEqual(formas(`const a = Object.values(erros).some((m) => m.includes("código de gerente"));`), ["values-some"]);
  assert.deepEqual(formas(`const a = Object.values(e.fields).some((m) => m.toLowerCase().includes("custo"));`), ["values-some"]);
  assert.deepEqual(formas(`const a = Object.values(fields).find((m) => m.startsWith("Preço"));`), ["values-some"]);
  assert.deepEqual(formas(`const a = Object.values(erros)\n  .some((m) =>\n    m.includes("x"));`), ["values-some"]);
  assert.deepEqual(formas(`const a = Object.values(erros).map((m) => m.toUpperCase());`), []);
});

test("procurar frase na mensagem de um campo reprova", () => {
  assert.deepEqual(formas(`const a = (erros.desconto ?? "").includes("gerente");`), ["campo"]);
  assert.deepEqual(formas(`const a = erros.desconto?.includes("gerente");`), ["campo"]);
  assert.deepEqual(formas(`const a = e.fields.itens.startsWith("x");`), ["campo"]);
  assert.deepEqual(formas(`const a = !!erros.desconto;`), []);
});

test("variável que guarda a mensagem e é procurada por frase reprova (passoDoErro de antes)", () => {
  const antes = `function passo(campos, mensagem) {\n  const m = mensagem.toLowerCase();\n  if (m.includes("gerente") || m.includes("limite de crédito") || m.includes("abaixo do custo")) return 2;\n}`;
  assert.deepEqual(formas(antes), ["variavel-de-texto", "variavel-de-texto", "variavel-de-texto"]);
  assert.deepEqual(formas(`const m = mensagem.toLowerCase();\nconst n = outra.includes("x");`), []);
  assert.deepEqual(formas(`const t = busca.trim().toLowerCase();\nif (nome.includes(t)) x();`), []);
});

test("o trecho de antes do ROB-64 (Form.tsx e passos.tsx) reprovava", () => {
  const form = `if (e.message.includes("limite de crédito")) setPedeLimite(true);\nconst pedeGerente = pedeLimite || (erros.desconto ?? "").includes("gerente") || Object.values(erros).some((m) => m.includes("código de gerente")) || Object.values(erros).some((m) => m.includes("abaixo do custo"));`;
  assert.equal(analisar(form).length, 4);
});

test("a linha do achado é a certa", () => {
  const a = analisar(`const a = 1;\nconst b = 2;\nif (e.message.includes("x")) z();`);
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 3);
});

// verificar: arquivo novo reprova; no teto passa; abaixo do teto e teto sem ocorrência avisam; teste não conta.
function raizCom(arquivos, teto = {}) {
  const raiz = mkdtempSync(join(tmpdir(), "decisao-texto-"));
  mkdirSync(join(raiz, "scripts"), { recursive: true });
  mkdirSync(join(raiz, "apps/web/src/pages"), { recursive: true });
  writeFileSync(join(raiz, "scripts/check-decisao-texto.teto.json"), JSON.stringify(teto));
  for (const [nome, conteudo] of Object.entries(arquivos)) writeFileSync(join(raiz, "apps/web/src/pages", nome), conteudo);
  return raiz;
}
const RUIM = `if (e.message.includes("x")) y();`;

test("verificar: arquivo com decisão por texto reprova e cita o arquivo e a linha", () => {
  const r = verificar(raizCom({ "A.tsx": RUIM, "B.tsx": `if (ehProblema(e, "x")) y();` }));
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/A\.tsx:1 \[message\]/);
});

test("verificar: no teto passa; acima do teto reprova; abaixo e sumido avisam", () => {
  const teto = { "apps/web/src/pages/A.tsx": { max: 1, motivo: "não é da nossa API" } };
  assert.deepEqual(verificar(raizCom({ "A.tsx": RUIM }, teto)), { erros: [], avisos: [] });
  assert.equal(verificar(raizCom({ "A.tsx": `${RUIM}\n${RUIM}` }, teto)).erros.length, 1);
  assert.equal(verificar(raizCom({ "A.tsx": "const a = 1;" }, teto)).avisos.length, 1);
  assert.equal(verificar(raizCom({ "A.tsx": RUIM }, { ...teto, "apps/web/src/pages/Z.tsx": { max: 1 } })).avisos.length, 1);
});

test("verificar: arquivo de teste fica de fora", () => {
  assert.deepEqual(verificar(raizCom({ "A.test.tsx": RUIM })), { erros: [], avisos: [] });
});
