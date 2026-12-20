// Testa o scripts/check-apierror.mjs com código sintético. Rode: node --test scripts/check-apierror.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { analisar, analisarStatus, verificar } from "./check-apierror.mjs";

test("código bom passa: daResposta, comentário ou texto", () => {
  assert.deepEqual(analisar(`throw await ApiError.daResposta(res);`), []);
  assert.deepEqual(analisar(`// throw new ApiError(500, {});\nconst a = 1;`), []);
  assert.deepEqual(analisar(`if (e instanceof ApiError) return e.status;`), []);
});

test("ApiError montado à mão reprova, com a linha certa", () => {
  const a = analisar("const x = 1;\nthrow new ApiError(r.status, problem ?? {});");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`throw new  ApiError (404, {})`).length, 1);
});

// DUP-83: status do erro da API conferido à mão fora de lib/erro.ts.
test("status conferido à mão reprova nas formas &&, || e ?:", () => {
  assert.equal(analisarStatus(`if (e instanceof ApiError && e.status === 404) x();`).length, 1);
  assert.equal(analisarStatus(`const p = estado.error instanceof ApiError && estado.error.status === 404;`).length, 1);
  assert.equal(analisarStatus(`if (!(e instanceof ApiError) || e.status !== 401) throw e;`).length, 1);
  assert.equal(analisarStatus(`return e instanceof ApiError ? (e.status === 404 ? "a" : e.message) : "b";`).length, 1);
  assert.equal(analisarStatus(`if (e instanceof ApiError && e.status >= 400 && e.status < 500) c = null;`).length, 1);
});

// DUP-85: o atalho `as { status` lê o status de qualquer erro sem passar por lib/erro.ts.
test("status lido por `as { status` reprova", () => {
  assert.equal(analisarStatus(`if ((anexos.error as { status?: number } | null)?.status === 403) x();`).length, 1);
  assert.equal(analisarStatus(`retry: (n, e) => n < 1 && !(e as { status?: number }).status,`).length, 1);
  assert.equal(analisarStatus(`const s = (e as {status: number}).status;`).length, 1);
  assert.deepEqual(analisarStatus(`const o = x as { estado: string };`), []);
  assert.deepEqual(analisarStatus(`// (e as { status?: number }).status\nconst a = 1;`), []);
});

test("status pelo helper, objeto já tipado ou comentário passam", () => {
  assert.deepEqual(analisarStatus(`if (ehStatus(e, 429, 403)) x();`), []);
  assert.deepEqual(analisarStatus(`if (e instanceof ApiError && statusDe(e) !== 401) x();`), []);
  assert.deepEqual(analisarStatus(`if (x.status >= 500 || x.status === 429) return { rede: true };`), []);
  assert.deepEqual(analisarStatus(`if (e instanceof ApiError) toast(e.message);`), []);
  assert.deepEqual(analisarStatus(`// e instanceof ApiError && e.status === 404\nconst a = 1;`), []);
});

test("trecho plantado reprova com teto zero; lib/erro.ts fica de fora", () => {
  const raiz = mkdtempSync(join(tmpdir(), "apierror-"));
  mkdirSync(join(raiz, "apps/web/src/lib"), { recursive: true });
  mkdirSync(join(raiz, "apps/web/src/pages"), { recursive: true });
  writeFileSync(join(raiz, "apps/web/src/lib/erro.ts"), `export const ehNaoEncontrado = (e) => e instanceof ApiError && e.status === 404;\n`);
  assert.deepEqual(verificar(raiz, {}).erros, []);
  writeFileSync(join(raiz, "apps/web/src/pages/Tela.tsx"), `const a = 1;\nif (e instanceof ApiError && e.status === 409) recarregar();\n`);
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /apps\/web\/src\/pages\/Tela\.tsx:2 /);
  assert.match(r.erros[0], /ehStatus/);
  // DUP-85: `as { status` plantado também reprova
  writeFileSync(join(raiz, "apps/web/src/pages/Outra.tsx"), `const a = 1;\nconst b = 2;\nif ((q.error as { status?: number } | null)?.status === 403) esconder();\n`);
  const r2 = verificar(raiz, {});
  assert.equal(r2.erros.length, 2);
  assert.ok(r2.erros.some((e) => /apps\/web\/src\/pages\/Outra\.tsx:3 /.test(e)));
  writeFileSync(join(raiz, "apps/web/src/pages/Outra.tsx"), `const a = 1;\n`);
  // teste de fora (.test.) não conta
  writeFileSync(join(raiz, "apps/web/src/pages/Tela.test.ts"), `if (e instanceof ApiError && e.status === 409) x();\n`);
  assert.equal(verificar(raiz, {}).erros.length, 1);
});

test("o repositório passa", () => {
  assert.deepEqual(verificar(join(import.meta.dirname, "..")).erros, []);
});

test("problem.type lido à mão reprova (DUP-106b), com a linha certa", async () => {
  const { analisarTipo } = await import("./check-apierror.mjs");
  const ruim = "const a = 1;\nsetX(e instanceof ApiError && !!e.problem.type?.endsWith(\"/frete-conexao\"));\nif (problem?.type?.includes(\"x\")) {}\nif (p.problem.type === \"/problemas/y\") {}";
  const a = analisarTipo(ruim);
  assert.deepEqual(a.map((x) => x.linha), [2, 3, 4]);
});

test("leitura pelo codigo passa, e type de outro objeto (MIME) não conta (DUP-106b)", async () => {
  const { analisarTipo } = await import("./check-apierror.mjs");
  assert.deepEqual(analisarTipo(`if (e instanceof ApiError && e.codigo === "frete-conexao") return 1;`), []);
  assert.deepEqual(analisarTipo(`if (arq.type.startsWith("image/")) return 1;`), []);
  assert.deepEqual(analisarTipo(`// problem.type.endsWith("/x") (comentário)`), []);
});

// DUP-145: qualquer leitura de problem.type e o prefixo `/problemas/` fora do api-client reprovam, na web e no console, com teto zero.
test("problem.type lido de qualquer forma e o prefixo /problemas/ reprovam (DUP-145)", async () => {
  const { analisarTipo } = await import("./check-apierror.mjs");
  assert.equal(analisarTipo(`const t = e.problem.type;`).length, 1);
  assert.equal(analisarTipo(`const t = e.problem?.type ?? "";`).length, 1);
  assert.equal(analisarTipo(`return t.replace("/problemas/", "");`).length, 1);
  assert.equal(analisarTipo("const c = `/problemas/${x}`;").length, 1);
  assert.deepEqual(analisarTipo(`if (ehProblema(e, "frete-conexao")) return 1;`), []);
  assert.deepEqual(analisarTipo(`if (erro.ehProblema("versao_desatualizada")) return 1;`), []);
  assert.deepEqual(analisarTipo(`const c = e.codigo;`), []);
  assert.deepEqual(analisarTipo(`// problem.type e "/problemas/x" num comentário`), []);
});

test("tela e console plantados reprovam; packages/api-client fica de fora (DUP-145)", () => {
  const raiz = mkdtempSync(join(tmpdir(), "apierror-tipo-"));
  for (const d of ["apps/web/src/pages", "apps/console/src", "packages/api-client/src"]) mkdirSync(join(raiz, d), { recursive: true });
  writeFileSync(join(raiz, "packages/api-client/src/problema.ts"), `const t = this.problem.type ?? ""; t.startsWith("/problemas/");\n`);
  assert.deepEqual(verificar(raiz, {}).erros, []);
  writeFileSync(join(raiz, "apps/web/src/pages/Tela.tsx"), `const a = 1;\nconst t = e.problem.type;\n`);
  writeFileSync(join(raiz, "apps/console/src/Painel.tsx"), `const c = e.problem?.type?.slice(10);\n`);
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 2);
  assert.ok(r.erros.some((m) => /apps\/web\/src\/pages\/Tela\.tsx:2 /.test(m)));
  assert.ok(r.erros.some((m) => /apps\/console\/src\/Painel\.tsx:1 /.test(m) && /ehProblema/.test(m)));
});
