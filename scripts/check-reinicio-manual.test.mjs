// Testa o scripts/check-reinicio-manual.mjs com código sintético bom e ruim. Rode: node --test scripts/check-reinicio-manual.test.mjs
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { achar, verificar } from "./check-reinicio-manual.mjs";

test("pega o efeito que só zera estado, com bloco, forma curta e várias chaves", () => {
  assert.deepEqual(achar('useEffect(() => {\n  setAberto(false);\n  setQ("");\n}, [id]);'), [1]);
  assert.deepEqual(achar("x;\nuseEffect(() => setPagina(1), [filtro, q]);"), [2]);
  assert.equal(achar("useEffect(() => { setSel([]); setMsg(null); setN(0); setT('x'); setV(vazio); }, [r]);").length, 1);
  assert.equal(achar("useEffect(() => {\n  setA(false)\n  setB('')\n}, [id]);").length, 1, "sem ponto e vírgula");
  assert.equal(achar("useEffect(() => {\n  setA('a;b')\n}, [id]);").length, 1, "`;` dentro de um texto");
});
test("passa o que não é só reinício: valor que muda, condição, outra chamada, sem chave", () => {
  assert.equal(achar("useEffect(() => setBase(dados.x), [dados]);").length, 0);
  assert.equal(achar("useEffect(() => setF((x) => ({ ...x, a: 1 })), [id]);").length, 0);
  assert.equal(achar("useEffect(() => { if (ajuda) setAssist(null); }, [ajuda]);").length, 0);
  assert.equal(achar("useEffect(() => { setA(false); carregar(); }, [id]);").length, 0);
  assert.equal(achar("useEffect(() => { setA(false); }, []);").length, 0, "só na montagem não é «ao trocar de chave»");
  assert.equal(achar("useEffect(() => { setA(false); });").length, 0, "sem lista de dependências");
  assert.equal(achar("useEffect(() => setA(`x${id}`), [id]);").length, 0, "template com valor não é constante");
});
test("comentário não conta; // reinicio:ok com motivo libera, sem motivo não", () => {
  assert.equal(achar("// useEffect(() => setA(false), [id]);").length, 0);
  assert.equal(achar("// reinicio:ok o gancho roda antes do paint\nuseEffect(() => setA(false), [id]);").length, 0);
  assert.equal(achar("useEffect(() => setA(false), [id]); // reinicio:ok motivo").length, 0, "na mesma linha");
  assert.equal(achar("// reinicio:ok\nuseEffect(() => setA(false), [id]);").length, 1, "sem motivo não vale");
});

test("QUAL-50: pega `function () {…}` (nomeada ou não) e `setX<tipo>(constante)`", () => {
  assert.deepEqual(achar("useEffect(function () {\n  setA(false);\n}, [id]);"), [1]);
  assert.equal(achar("useEffect(function reinicia() { setA(false); setB(''); }, [id, q]);").length, 1, "função nomeada");
  assert.equal(achar("useEffect(function() { setA(0) }, [id]);").length, 1, "sem espaço e sem ponto e vírgula");
  assert.equal(achar("useEffect(() => { setA<number>(0); }, [id]);").length, 1, "tipo simples");
  assert.equal(achar("useEffect(() => setA<string | null>(null), [id]);").length, 1, "tipo união, forma curta");
  assert.equal(achar("useEffect(() => { setA<Foo[]>([]); setB<Array<Foo>>([]); }, [id]);").length, 1, "tipo com colchetes e `<…>` aninhado");
  assert.equal(achar("useEffect(() => { setA<() => void>(null); }, [id]);").length, 1, "seta dentro do tipo");
  assert.equal(achar("useEffect(function () {\n  setA<number>(0);\n  setB<string | null>(null);\n}, [id]);").length, 1, "os dois juntos");
  assert.equal(achar("useEffect(function () { setA<number>(0); setB(1); }, [id]); useEffect(() => setC<number>(0), [id]);").length, 2, "um por efeito");
});
test("QUAL-50: não pega `function` que faz outra coisa, valor que muda, `async`, sem chave; o marcador libera", () => {
  assert.equal(achar("useEffect(function () { setA(dados.x); }, [id]);").length, 0, "valor que muda");
  assert.equal(achar("useEffect(function () { setA<number>(dados.x); }, [id]);").length, 0, "valor que muda, com tipo");
  assert.equal(achar("useEffect(function () { setA(false); return () => {}; }, [id]);").length, 0, "devolve limpeza");
  assert.equal(achar("useEffect(function () { setA(false); carregar(); }, [id]);").length, 0, "faz outra coisa");
  assert.equal(achar("useEffect(function () { setA(false); }, []);").length, 0, "só na montagem");
  assert.equal(achar("useEffect(function () { setA(false); });").length, 0, "sem lista de dependências");
  assert.equal(achar("useEffect(function (x) { setA(false); }, [id]);").length, 0, "com parâmetro");
  assert.equal(achar("useEffect(async function () { setA(false); }, [id]);").length, 0, "async fica de fora");
  assert.equal(achar("useEffect(async () => { setA(false); }, [id]);").length, 0, "seta async fica de fora");
  assert.equal(achar("useEffect(() => { setA<Foo>(f()); }, [id]);").length, 0, "chamada não é constante");
  assert.equal(achar("// reinicio:ok o gancho roda antes do paint\nuseEffect(function () { setA<number>(0); }, [id]);").length, 0, "marcador libera");
  assert.equal(achar("// reinicio:ok\nuseEffect(function () { setA<number>(0); }, [id]);").length, 1, "marcador sem motivo não vale");
});

function raiz(arquivos, teto) {
  const r = mkdtempSync(join(tmpdir(), "reinicio-"));
  mkdirSync(join(r, "scripts"), { recursive: true });
  writeFileSync(join(r, "scripts", "check-reinicio-manual.teto.json"), JSON.stringify(teto));
  for (const [rel, src] of Object.entries(arquivos)) {
    mkdirSync(join(r, "apps/web/src", rel, ".."), { recursive: true });
    writeFileSync(join(r, "apps/web/src", rel), src);
  }
  return r;
}
const RUIM = "useEffect(() => setA(false), [id]);\n";
test("teto: efeito novo reprova; dentro do teto passa; abaixo do teto avisa; o gancho e os testes ficam de fora", () => {
  const r = raiz({ "pages/A.tsx": RUIM, "pages/A.test.tsx": RUIM, "lib/useReiniciarAoTrocar.ts": RUIM }, {});
  try {
    const sem = verificar(r);
    assert.equal(sem.erros.length, 1);
    assert.match(sem.erros[0], /pages\/A\.tsx.*useReiniciarAoTrocar/s);
    const com = verificar(r, { "apps/web/src/pages/A.tsx": { max: 1, motivo: "x" } });
    assert.deepEqual([com.erros.length, com.avisos.length, com.total], [0, 0, 1]);
    const folga = verificar(r, { "apps/web/src/pages/A.tsx": { max: 2, motivo: "x" } });
    assert.deepEqual([folga.erros.length, folga.avisos.length], [0, 1]);
    const sumiu = verificar(r, { "apps/web/src/pages/A.tsx": { max: 1, motivo: "x" }, "apps/web/src/pages/B.tsx": { max: 1, motivo: "x" } });
    assert.equal(sumiu.avisos.length, 1);
  } finally { rmSync(r, { recursive: true, force: true }); }
});
