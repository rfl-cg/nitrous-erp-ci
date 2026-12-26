// Rode: node --test scripts/check-salvar-unico.test.mjs
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { achar, verificar } from "./check-salvar-unico.mjs";

test("achar: pega o botão com onClick={salvar|gravar|enviar|criar|confirmar|emitir} sem disabled", () => {
  for (const nome of ["salvar", "gravar", "enviar", "criar", "confirmar", "emitir"]) {
    assert.deepEqual(achar(`<button className="btn primary" onClick={${nome}}>Ok</button>`), [1], nome);
  }
  assert.deepEqual(achar("ok\n<button onClick={salvar}>A</button>\n<button onClick={ enviar }>B</button>"), [2, 3]);
});

test("achar: com disabled (ou aria-disabled só não conta) a trava existe", () => {
  assert.deepEqual(achar("<button onClick={salvar} disabled={ocupado}>Ok</button>"), []);
  assert.deepEqual(achar("<button disabled={salvando} onClick={salvar}>Ok</button>"), []);
  assert.deepEqual(achar("<button onClick={salvar} disabled>Ok</button>"), []);
  assert.deepEqual(achar("<button onClick={salvar} aria-disabled={x}>Ok</button>"), [1]);
});

test("achar: a tag em várias linhas e com `>` dentro de uma expressão", () => {
  assert.deepEqual(achar('<button\n  className="btn"\n  onClick={salvar}\n  data-testid="x"\n>\n  Ok\n</button>'), [1]);
  assert.deepEqual(achar('<button\n  className="btn"\n  onClick={salvar}\n  disabled={a > b || !(x => x)(1)}\n>\n  Ok\n</button>'), []);
  assert.deepEqual(achar('<button onClick={salvar} title="a > b">Ok</button>'), [1]);
  assert.deepEqual(achar('<button onClick={salvar} data-x={() => 1}>Ok</button>'), [1]);
  // o `disabled` de outra tag, depois da abertura, não vale para este botão
  assert.deepEqual(achar("<button onClick={salvar}>Ok</button>\n<input disabled />"), [1]);
});

test("achar: função com outro nome, outro handler e outro elemento passam", () => {
  assert.deepEqual(achar("<button onClick={aoSalvar}>Ok</button>"), []);
  assert.deepEqual(achar("<button onClick={() => salvar()}>Ok</button>"), []);
  assert.deepEqual(achar("<button onClick={salvarTudo}>Ok</button>"), []);
  assert.deepEqual(achar("<button onClick={onClose}>Cancelar</button>"), []);
  assert.deepEqual(achar("<Botao onClick={salvar}>Ok</Botao>"), []);
  assert.deepEqual(achar("<buttonGroup onClick={salvar}>Ok</buttonGroup>"), []);
  assert.deepEqual(achar("<button onSubmit={salvar}>Ok</button>"), []);
});

test("achar: comentário não conta", () => {
  assert.deepEqual(achar("// <button onClick={salvar}>Ok</button>"), []);
  assert.deepEqual(achar("{/* <button onClick={salvar}>Ok</button> */}"), []);
  assert.deepEqual(achar("<button onClick={salvar} /* disabled */>Ok</button>"), [1]);
});

test("achar: `// salvar-unico:ok <motivo>` na linha, na de cima ou na do onClick libera; sem motivo não", () => {
  assert.deepEqual(achar("// salvar-unico:ok função síncrona\n<button onClick={salvar}>Ok</button>"), []);
  assert.deepEqual(achar("{/* salvar-unico:ok idempotência */}\n<button onClick={salvar}>Ok</button>"), []);
  assert.deepEqual(achar("<button onClick={salvar}>Ok</button> {/* salvar-unico:ok motivo */}"), []);
  assert.deepEqual(achar("<button\n  onClick={salvar} // salvar-unico:ok motivo\n>Ok</button>"), []);
  assert.deepEqual(achar("// salvar-unico:ok\n<button onClick={salvar}>Ok</button>"), [2]);
  assert.deepEqual(achar("{/* salvar-unico:ok */}\n<button onClick={salvar}>Ok</button>"), [2]);
  assert.deepEqual(achar("// salvar-unico:ok motivo\nx\n<button onClick={salvar}>Ok</button>"), [3]);
});

function raizCom(arquivos, teto) {
  const raiz = mkdtempSync(join(tmpdir(), "salvar-unico-"));
  mkdirSync(join(raiz, "scripts"), { recursive: true });
  if (teto) writeFileSync(join(raiz, "scripts", "check-salvar-unico.teto.json"), JSON.stringify(teto));
  for (const [rel, src] of Object.entries(arquivos)) {
    const p = join(raiz, "apps/web/src", rel);
    mkdirSync(join(p, ".."), { recursive: true });
    writeFileSync(p, src);
  }
  return raiz;
}

test("verificar: reprova botão novo (teto zero), ignora *.test.* e respeita o teto por arquivo", () => {
  const src = "<button onClick={salvar}>Ok</button>";
  const raiz = raizCom({ "pages/A.tsx": src, "pages/A.test.tsx": src, "pages/B.tsx": "<button onClick={salvar} disabled={o}>Ok</button>" });
  const r = verificar(raiz);
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/A\.tsx: 1 botão\(ões\) .* sem `disabled`, o teto é 0/);
  assert.equal(r.total, 1);

  assert.deepEqual(verificar(raiz, { "apps/web/src/pages/A.tsx": { max: 1, motivo: "x" } }).erros, []);
  const folga = verificar(raiz, { "apps/web/src/pages/A.tsx": { max: 2, motivo: "x" } });
  assert.deepEqual(folga.erros, []);
  assert.equal(folga.avisos.length, 1);
});

test("verificar: arquivo do teto sem botão sem trava vira aviso para tirar do teto", () => {
  const r = verificar(raizCom({ "pages/B.tsx": "<button onClick={salvar} disabled={o}>Ok</button>" }), { "apps/web/src/pages/B.tsx": { max: 1, motivo: "x" } });
  assert.deepEqual(r.erros, []);
  assert.equal(r.avisos.length, 1);
});
