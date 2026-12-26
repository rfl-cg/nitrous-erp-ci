// Testa o scripts/check-catch-mudo.mjs com código sintético. Rode: node --test scripts/check-catch-mudo.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { catchesMudos, verificar } from "./check-catch-mudo.mjs";

const linhas = (fonte) => catchesMudos(fonte).map((c) => c.linha);

test("`.catch` que engole a falha sem motivo é achado: undefined, null, {} e ({})", () => {
  assert.deepEqual(linhas("a().catch(() => undefined);"), [1]);
  assert.deepEqual(linhas("a().catch(() => null);"), [1]);
  assert.deepEqual(linhas("a().catch(() => {});"), [1]);
  assert.deepEqual(linhas("a().catch(() => ({}));"), [1]);
  assert.deepEqual(linhas("a()\n  .then(f)\n  .catch( () =>   undefined )\n;"), [3]);
  assert.deepEqual(linhas("x();\na().catch(() => null);\nb().catch(() => {});"), [2, 3]);
});

test("com `// melhor-esforço: motivo` na linha ou na de cima, passa", () => {
  assert.deepEqual(linhas("a().catch(() => undefined); // melhor-esforço: miniatura é enfeite"), []);
  assert.deepEqual(linhas("// melhor-esforço: pré-carga do menu\na().catch(() => {});"), []);
  assert.deepEqual(linhas("// melhor-esforço:vibração\nvoid a().catch(() => null);"), []);
});

test("marcador sem motivo, longe demais ou de outra linha não vale", () => {
  assert.deepEqual(linhas("// melhor-esforço\na().catch(() => undefined);"), [2]);
  assert.deepEqual(linhas("// melhor-esforço:\na().catch(() => undefined);"), [2]);
  assert.deepEqual(linhas("// melhor-esforço: x\n\na().catch(() => undefined);"), [3]);
  assert.deepEqual(linhas("a().catch(() => null);\n// melhor-esforço: x"), [1]);
  assert.deepEqual(linhas("// melhor esforço: x\na().catch(() => null);"), [2]);
});

test("texto entre aspas e comentário não contam", () => {
  assert.deepEqual(linhas('const t = ".catch(() => undefined)";'), []);
  assert.deepEqual(linhas("const t = `exemplo: .catch(() => {})`;"), []);
  assert.deepEqual(linhas("// a().catch(() => undefined)"), []);
  assert.deepEqual(linhas("/* a().catch(() => null) */"), []);
});

test("`.catch` com tratamento e bloco com comentário dentro não contam", () => {
  assert.deepEqual(linhas("try { a(); } catch { /* sem rede: tenta de novo */ }"), []);
  assert.deepEqual(linhas('a().catch(() => toast("Não foi possível.", "erro"));'), []);
  assert.deepEqual(linhas("a().catch(() => {\n  /* sem rede: segue */\n});"), []);
  assert.deepEqual(linhas("a().catch(() => {\n  // sem rede: segue\n});"), []);
});

test("as formas que escapavam (QUAL-32): parâmetro do erro, bloco com return, void 0, [], \"\", false, 0, noop, function e .then(undefined, …)", () => {
  const mudas = [
    "a().catch((e) => {});",
    "a().catch((_) => null);",
    "a().catch(e => undefined);",
    "a().catch((e: unknown) => {});",
    "a().catch(() => { return null; });",
    "a().catch(() => { return; });",
    "a().catch((e) => {\n  return undefined;\n});",
    "a().catch(() => void 0);",
    "a().catch(() => []);",
    "a().catch(() => [] as T[]);",
    'a().catch(() => "");',
    "a().catch(() => '');",
    "a().catch(() => ``);",
    "a().catch(() => false);",
    "a().catch(() => 0);",
    "a().catch(() => ({}) as Carga);",
    "a().catch(async () => {});",
    "a().catch(noop);",
    "a().catch(function () {});",
    "a().catch(function (e) { return null; });",
    "a().then(undefined, () => {});",
    "a().then(null, (e) => undefined);",
  ];
  for (const f of mudas) assert.deepEqual(linhas(f), [1], f);
  assert.deepEqual(linhas("x();\na()\n  .then(f)\n  .catch(\n    (e) => {\n      return null;\n    },\n  );"), [4]);
  assert.equal(catchesMudos("a().catch((e) => []);")[0].trecho, ".catch((e) => [])");
});

test("a mesma forma com `// melhor-esforço: motivo` passa; o marcador vale na linha ou na de cima", () => {
  assert.deepEqual(linhas("a().catch((e) => {}); // melhor-esforço: enfeite"), []);
  assert.deepEqual(linhas("// melhor-esforço: enfeite\na().catch(() => []);"), []);
  assert.deepEqual(linhas("a().catch(() => { return null; }); // melhor-esforço: miniatura"), []);
  assert.deepEqual(linhas("// melhor-esforço: pré-carga\na().catch(noop);"), []);
  assert.deepEqual(linhas("// melhor-esforço: pré-carga\na().then(undefined, () => {});"), []);
  assert.deepEqual(linhas("// melhor-esforço\na().catch((e) => {});"), [2]);
});

test(".catch que trata a falha, devolve valor com sentido ou tem comentário dentro não conta", () => {
  assert.deepEqual(linhas('a().catch((e) => { toast("Não foi possível.", "erro"); });'), []);
  assert.deepEqual(linhas("a().catch((e) => { setErro(msgErro(e)); return null; });"), []);
  assert.deepEqual(linhas('a().catch((e) => { toast("x", "erro"); return [] as T[]; });'), []);
  assert.deepEqual(linhas("a().catch((e) => setErro(true));"), []);
  assert.deepEqual(linhas("a().catch(() => vivo && setErro(true));"), []);
  assert.deepEqual(linhas("a().catch(() => nulo);"), []);
  assert.deepEqual(linhas("a().catch(() => 0.5);"), []);
  assert.deepEqual(linhas('a().catch(() => "indisponível");'), []);
  assert.deepEqual(linhas("a().catch(() => [1]);"), []);
  assert.deepEqual(linhas("a().catch(() => { return nulo; });"), []);
  assert.deepEqual(linhas("a().catch(() => ({ erro: true }));"), []);
  assert.deepEqual(linhas("a().catch(noopTambem);"), []);
  assert.deepEqual(linhas("a().then(f, (e) => {});"), []);
  assert.deepEqual(linhas("a().catch((e) => {\n  // sem rede: segue\n});"), []);
  assert.deepEqual(linhas("a().catch((e) => { /* sem rede: segue */ return null; });"), []);
  assert.deepEqual(linhas('const t = ".catch((e) => {})";'), []);
  assert.deepEqual(linhas("// a().catch((e) => null)"), []);
  assert.deepEqual(linhas("/* a().then(undefined, () => {}) */"), []);
});

test("`try { … } catch {}` mudo (QUAL-38): sem parâmetro, com `(e)`, com tipo e com `return` de valor vazio", () => {
  const mudas = [
    "try { a(); } catch {}",
    "try { a(); } catch { }",
    "try { a(); } catch (e) {}",
    "try { a(); } catch (e: unknown) {}",
    "try { a(); } catch (_) { return; }",
    "try { return a(); } catch { return null; }",
    "try { return a(); } catch { return undefined; }",
    "try { return a(); } catch { return false; }",
    "try { return a(); } catch { return []; }",
    "try { return a(); } catch { return {}; }",
    "try { return a(); } catch { return 0; }",
    'try { return a(); } catch { return ""; }',
    "try { return a(); } catch { return void 0; }",
    "try {\n  a();\n} catch {\n}",
    "try {\n  return a();\n} catch (e) {\n  return null;\n} finally {\n  b();\n}",
  ];
  for (const f of mudas) assert.equal(catchesMudos(f).length, 1, f);
  assert.equal(catchesMudos("try {\n  return a();\n} catch {\n  return false;\n}")[0].linha, 3);
  assert.equal(catchesMudos("try { a(); } catch (e) {}")[0].trecho, "catch (e) {}");
});

test("`try/catch` com motivo escrito passa: marcador na linha, na de cima, dentro do bloco e comentário livre dentro", () => {
  assert.deepEqual(linhas("try { a(); } catch {} // melhor-esforço: enfeite"), []);
  assert.deepEqual(linhas("// melhor-esforço: já parado\ntry { a(); } catch {}"), []);
  assert.deepEqual(linhas("try { a(); } catch { /* melhor-esforço: já parado */ }"), []);
  assert.deepEqual(linhas("try {\n  return a();\n} catch {\n  // melhor-esforço: sem armazenamento\n  return null;\n}"), []);
  assert.deepEqual(linhas("try { a(); } catch { /* já parado */ }"), []);
  assert.deepEqual(linhas("try {\n  a();\n} catch {\n  // sem rede: segue\n}"), []);
  assert.deepEqual(linhas("// melhor-esforço\ntry { a(); } catch {}"), [2]);
  assert.deepEqual(linhas("// melhor-esforço:\ntry { a(); } catch {}"), [2]);
  assert.deepEqual(linhas("/* melhor-esforço: */\ntry { a(); } catch {}"), [2]);
  assert.deepEqual(linhas("// melhor-esforço: x\n\ntry { a(); } catch {}"), [3]);
});

test("`catch` que trata (toast, console, reportar, set…) ou devolve valor com sentido não conta; o `.catch` da promessa não vira `catch` duas vezes", () => {
  assert.deepEqual(linhas('try { a(); } catch { toast("Não foi possível.", "erro"); }'), []);
  assert.deepEqual(linhas("try { a(); } catch (e) { console.error(e); }"), []);
  assert.deepEqual(linhas("try { a(); } catch (e) { reportar(e); return null; }"), []);
  assert.deepEqual(linhas("try { a(); } catch { setErro(true); }"), []);
  assert.deepEqual(linhas("try { a(); } catch (e) { throw e; }"), []);
  assert.deepEqual(linhas("try { a(); } catch { return nulo; }"), []);
  assert.deepEqual(linhas('try { a(); } catch { return "indisponível"; }'), []);
  assert.deepEqual(linhas('const t = "try { a(); } catch {}";'), []);
  assert.deepEqual(linhas("// try { a(); } catch {}"), []);
  assert.equal(catchesMudos("a().catch(() => {});").length, 1);
  assert.equal(catchesMudos("a().catch(() => {}).finally(f);").length, 1);
});

test("`try` aninhado: cada `catch` mudo conta uma vez, na sua linha", () => {
  assert.deepEqual(linhas("try {\n  try { a(); } catch {}\n} catch {}"), [2, 3]);
  assert.deepEqual(linhas("try {\n  try { a(); } catch {} // melhor-esforço: interno\n} catch (e) { toast(msg(e), \"erro\"); }"), []);
  assert.deepEqual(linhas("try {\n  try { a(); } catch { setX(1); }\n} catch { return null; }"), [3]);
  assert.deepEqual(linhas("try {\n  a();\n} catch {\n  try { b(); } catch {}\n}"), [4]);
});

function projeto(arquivos) {
  const raiz = mkdtempSync(join(tmpdir(), "catch-mudo-"));
  for (const [rel, fonte] of Object.entries(arquivos)) {
    const p = join(raiz, rel);
    mkdirSync(join(p, ".."), { recursive: true });
    writeFileSync(p, fonte);
  }
  return raiz;
}

test("verificar: o `catch` mudo de `try` entra no mesmo teto por arquivo", () => {
  const raiz = projeto({
    "apps/web/src/lib/a.ts": "export const x = () => { try { return f(); } catch { return null; } };\nexport const y = () => { try { g(); } catch {} };\nexport const z = () => { try { g(); } catch { /* já parado */ } };\n",
  });
  const a = "apps/web/src/lib/a.ts";
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /a\.ts: 2 \.catch\/catch mudo\(s\), o teto é 0/);
  assert.deepEqual(verificar(raiz, { [a]: { max: 2, motivo: "x" } }).erros, []);
});

test("verificar: dentro do teto passa; acima, fora do teto e abaixo avisam; teste não conta", () => {
  const raiz = projeto({
    "apps/web/src/pages/a/Tela.tsx": "a().catch(() => undefined);\nb().catch(() => null);\n",
    "apps/web/src/pages/a/Tela.test.tsx": "a().catch(() => undefined);\n",
    "apps/web/src/lib/ok.ts": "a().catch(() => undefined); // melhor-esforço: enfeite\n",
  });
  const tela = "apps/web/src/pages/a/Tela.tsx";
  assert.deepEqual(verificar(raiz, { [tela]: { max: 2, motivo: "x" } }).erros, []);
  const acima = verificar(raiz, { [tela]: { max: 1, motivo: "x" } });
  assert.equal(acima.erros.length, 1);
  assert.match(acima.erros[0], /2 \.catch\/catch mudo\(s\), o teto é 1/);
  const fora = verificar(raiz, {});
  assert.equal(fora.erros.length, 1);
  assert.match(fora.erros[0], /Tela\.tsx:1 /);
  const abaixo = verificar(raiz, { [tela]: { max: 3, motivo: "x" } });
  assert.deepEqual(abaixo.erros, []);
  assert.equal(abaixo.avisos.length, 1);
  const sumiu = verificar(raiz, { [tela]: { max: 2, motivo: "x" }, "apps/web/src/lib/ok.ts": { max: 1, motivo: "x" } });
  assert.match(sumiu.avisos[0], /ok\.ts: nenhum/);
});

test("ROB-83: `catch (e) { if (e instanceof ApiError) { … } }` sem nada depois do `if` é achado; com `else` ou instrução depois, não", () => {
  assert.deepEqual(linhas("try {\n  await a();\n} catch (e) {\n  if (e instanceof ApiError) {\n    setErros(e.fields);\n  }\n}"), [3]);
  assert.deepEqual(linhas("try { a(); } catch (err: unknown) { if (err instanceof ApiError) { if (x) { y(); } } }"), [1]);
  assert.deepEqual(linhas('try { a(); } catch (e) { if (e instanceof ApiError) { setErros(e.fields); } else toast(msgErro(e, "Não foi possível salvar."), "erro"); }'), []);
  assert.deepEqual(linhas('try { a(); } catch (e) { if (e instanceof ApiError) { setErros(e.fields); } toast(msgErro(e), "erro"); }'), []);
  assert.deepEqual(linhas("try { a(); } catch (e) { if (e instanceof ApiError) { x(); } }\n// melhor-esforço: tela de rascunho"), [1]);
  assert.deepEqual(linhas("// melhor-esforço: rascunho\ntry { a(); } catch (e) { if (e instanceof ApiError) { x(); } }"), []);
  assert.deepEqual(linhas("try { a(); } catch (e) { if (!(e instanceof ApiError)) throw e; }"), []);
});
