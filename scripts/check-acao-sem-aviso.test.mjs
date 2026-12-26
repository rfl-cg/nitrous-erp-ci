// Testa o scripts/check-acao-sem-aviso.mjs com código sintético. Rode: node --test scripts/check-acao-sem-aviso.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { acoesSemAviso, verificar } from "./check-acao-sem-aviso.mjs";

const linhas = (fonte) => acoesSemAviso(fonte).map((c) => c.linha);

test("`const x = async` que faz `await api.` sem try nem .catch é achado", () => {
  assert.deepEqual(linhas("const excluir = async (id: string) => {\n  await api.call(api.client.DELETE(\"/x/{id}\", {}));\n  atualizar();\n};"), [1]);
  assert.deepEqual(linhas("const baixar = async () => {\n  const { blob } = await api.download(\"/x\");\n  salvar(blob);\n};"), [1]);
  assert.deepEqual(linhas("const a = async () => {\n  await apiEmpresa.call(x);\n};"), [1]);
  assert.deepEqual(linhas("const a = async () => {\n  await salvarMut.mutateAsync(corpo);\n};"), [1]);
  assert.deepEqual(linhas("x();\nconst a = async () => { await api.call(y); };"), [2]);
});

test("`onClick={async () => {` sem tratamento é achado, e a posição é a da linha do `onClick`", () => {
  const f = "<button\n  onClick={async () => {\n    if (!(await confirm(\"Revogar?\"))) return;\n    await api.call(api.client.DELETE(\"/chaves-api/{id}\", {}));\n  }}\n>";
  assert.deepEqual(linhas(f), [2]);
});

test("com parâmetro tipado, tipo de retorno e `const x: Tipo =` o manipulador também é lido", () => {
  assert.deepEqual(linhas("const a = async (sug: { id: string; tipo?: string | null }) => {\n  await api.call(x);\n};"), [1]);
  assert.deepEqual(linhas("const a = async (q: string): Promise<P[]> => {\n  const r = await api.call(x);\n  return r.items;\n};"), [1]);
  assert.deepEqual(linhas("const a: () => Promise<void> = async () => {\n  await api.call(x);\n};"), [1]);
});

test("com `try`, `.catch(` ou a chamada de rodar/executar/avisarFalha, passa", () => {
  assert.deepEqual(linhas("const a = async () => {\n  try {\n    await api.call(x);\n  } catch (e) {\n    toast(msgErro(e), \"erro\");\n  }\n};"), []);
  assert.deepEqual(linhas("const a = async () => {\n  await api.call(x).catch((e) => toast(msgErro(e), \"erro\"));\n};"), []);
  assert.deepEqual(linhas("const a = async () => {\n  await rodar(() => api.call(x));\n};"), []);
  assert.deepEqual(linhas("const a = async () => {\n  await executar(async () => { await api.call(x); });\n};"), []);
  assert.deepEqual(linhas("const a = async () => {\n  await avisarFalha(async () => { await api.call(x); }, \"Falhou.\")();\n};"), []);
});

test("a ação já embrulhada em `avisarFalha(async …)` não é um `const x = async`: passa", () => {
  assert.deepEqual(linhas("const excluir = avisarFalha(async (id: string) => {\n  await api.call(x);\n}, \"Não foi possível excluir.\");"), []);
});

test("`async` sem `await` de API, de corpo em expressão ou que só entrega a lambda, passa", () => {
  assert.deepEqual(linhas("const a = async () => {\n  await confirm(\"ok?\");\n  setX(1);\n};"), []);
  assert.deepEqual(linhas("const a = async () => api.call(x);"), []);
  assert.deepEqual(linhas("const a = async () => {\n  await run(() => api.call(x), [\"k\"], \"Salvo\");\n};"), []);
  assert.deepEqual(linhas("const a = () => {\n  api.call(x);\n};"), []);
});

test("comentário e texto entre aspas não contam", () => {
  assert.deepEqual(linhas("// const a = async () => {\n//   await api.call(x);\n// };"), []);
  assert.deepEqual(linhas("/* const a = async () => { await api.call(x); }; */"), []);
  assert.deepEqual(linhas("const t = \"const a = async () => { await api.call(x); }\";"), []);
  assert.deepEqual(linhas("const a = async () => {\n  // await api.call(x) fica para depois\n  setX(1);\n};"), []);
  assert.deepEqual(linhas("const a = async () => {\n  setX(\"await api.call(x)\");\n};"), []);
  // um `try` só no comentário ou no texto não conta como tratamento
  assert.deepEqual(linhas("const a = async () => {\n  // try { } catch\n  await api.call(x);\n};"), [1]);
});

test("`// acao-sem-aviso:ok motivo` na linha ou na de cima libera; sem motivo ou mais longe, não", () => {
  assert.deepEqual(linhas("const a = async () => { // acao-sem-aviso:ok busca do BuscaSelect já avisa\n  await api.call(x);\n};"), []);
  assert.deepEqual(linhas("// acao-sem-aviso:ok busca do BuscaSelect já avisa\nconst a = async () => {\n  await api.call(x);\n};"), []);
  assert.deepEqual(linhas("// acao-sem-aviso:ok\nconst a = async () => {\n  await api.call(x);\n};"), [2]);
  assert.deepEqual(linhas("// acao-sem-aviso: motivo\nconst a = async () => {\n  await api.call(x);\n};"), [2]);
  assert.deepEqual(linhas("// acao-sem-aviso:ok motivo\n\nconst a = async () => {\n  await api.call(x);\n};"), [3]);
});

test("dois manipuladores no mesmo arquivo: só o sem tratamento é achado; o `try` de um não vale para o outro", () => {
  const f = "const a = async () => {\n  try {\n    await api.call(x);\n  } catch (e) {\n    avisa(e);\n  }\n};\nconst b = async () => {\n  await api.call(y);\n};";
  assert.deepEqual(linhas(f), [8]);
});

test("limite conhecido: um `try` aninhado, que não cobre o `await api.`, já conta como tratamento", () => {
  assert.deepEqual(linhas("const a = async () => {\n  await api.call(x);\n  lista.forEach((i) => { try { f(i); } catch { /* */ } });\n};"), []);
});

test("limite conhecido: `async function` e método de objeto passam sem ser vistos", () => {
  assert.deepEqual(linhas("async function a() {\n  await api.call(x);\n}"), []);
  assert.deepEqual(linhas("const o = {\n  async a() {\n    await api.call(x);\n  },\n};"), []);
});

function projeto(arquivos) {
  const raiz = mkdtempSync(join(tmpdir(), "acao-sem-aviso-"));
  for (const [caminho, texto] of Object.entries(arquivos)) {
    const alvo = join(raiz, caminho);
    mkdirSync(join(alvo, ".."), { recursive: true });
    writeFileSync(alvo, texto);
  }
  return raiz;
}

test("verificar: dentro do teto passa; acima, fora do teto e abaixo avisam; teste não conta", () => {
  const ruim = "const a = async () => {\n  await api.call(x);\n};\nconst b = async () => {\n  await api.call(y);\n};\n";
  const raiz = projeto({
    "apps/web/src/pages/a/Tela.tsx": ruim,
    "apps/web/src/pages/a/Tela.test.tsx": ruim,
    "apps/web/src/lib/ok.ts": "const a = async () => {\n  try { await api.call(x); } catch { avisa(); }\n};\n",
  });
  const tela = "apps/web/src/pages/a/Tela.tsx";
  assert.deepEqual(verificar(raiz, { [tela]: { max: 2, motivo: "x" } }).erros, []);
  const acima = verificar(raiz, { [tela]: { max: 1, motivo: "x" } });
  assert.equal(acima.erros.length, 1);
  assert.match(acima.erros[0], /2 ação\(ões\) async .* o teto é 1/);
  const fora = verificar(raiz, {});
  assert.equal(fora.erros.length, 1);
  assert.match(fora.erros[0], /Tela\.tsx:1 /);
  const abaixo = verificar(raiz, { [tela]: { max: 3, motivo: "x" } });
  assert.deepEqual(abaixo.erros, []);
  assert.equal(abaixo.avisos.length, 1);
  const sumiu = verificar(raiz, { [tela]: { max: 2, motivo: "x" }, "apps/web/src/lib/ok.ts": { max: 1, motivo: "x" } });
  assert.match(sumiu.avisos[0], /ok\.ts: nenhuma/);
});
