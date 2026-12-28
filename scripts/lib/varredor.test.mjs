import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, relative } from "node:path";
import { argumentosDaChamada, arquivosDe, fechaChave, tira } from "./varredor.mjs";

test("comentário de linha e de bloco viram espaços e as quebras ficam", () => {
  const src = "a // x\nb /* y\nz */ c";
  const r = tira(src);
  assert.equal(r.length, src.length);
  assert.equal(r.split("\n").length, 3);
  assert.doesNotMatch(r, /[xyz]/);
  assert.match(r, /a\s+\n/);
  assert.match(r, /c$/);
});

test("// dentro de texto entre aspas ou template não corta a linha", () => {
  assert.equal(tira('const u = "http://x"; alert(1)'), 'const u = "http://x"; alert(1)');
  assert.equal(tira("const u = 'a//b'; f()"), "const u = 'a//b'; f()");
  assert.equal(tira("const u = `a//${b}`; f()"), "const u = `a//${b}`; f()");
  assert.equal(tira('const u = "a\\"//b"; f()'), 'const u = "a\\"//b"; f()');
});

test("/* dentro de texto não abre comentário", () => {
  const src = 'const g = "/*"; f() // fim';
  assert.equal(tira(src), 'const g = "/*"; f() '.padEnd(src.length));
});

test("literal de regex é apagado", () => {
  const r = tira("const re = /confirm(o|a)/g; x()");
  assert.doesNotMatch(r, /confirm/);
  assert.match(r, /x\(\)$/);
  assert.doesNotMatch(tira("if (/[/]alert\\(/.test(s)) f()"), /alert/);
});

test("divisão não é lida como regex", () => {
  assert.equal(tira("const m = a / b; alert(c / d)"), "const m = a / b; alert(c / d)");
});

test("URL em texto de JSX não corta a linha", () => {
  const src = '<a href="/x">http://exemplo.test</a> {alert(1)}';
  assert.equal(tira(src), src);
});

test("comentário depois de código na mesma linha some; o código fica", () => {
  const src = "alert(1) // confirm(2)";
  assert.equal(tira(src), "alert(1) ".padEnd(src.length));
});

test("comentário não fechado vai até o fim sem quebrar", () => {
  assert.equal(tira("a /* b"), "a".padEnd(6));
});

test("arquivosDe: extensão, exclusão, pasta ignorada e ordem alfabética", () => {
  const raiz = mkdtempSync(join(tmpdir(), "varredor-"));
  try {
    mkdirSync(join(raiz, "b/node_modules"), { recursive: true });
    mkdirSync(join(raiz, "a"), { recursive: true });
    for (const f of ["z.ts", "a/x.tsx", "a/x.test.tsx", "a/y.css", "b/w.ts", "b/node_modules/n.ts"]) writeFileSync(join(raiz, f), "");
    const rel = (it) => [...it].map((p) => relative(raiz, p));
    assert.deepEqual(rel(arquivosDe(raiz)), ["a/x.test.tsx", "a/x.tsx", "b/w.ts", "z.ts"]);
    assert.deepEqual(rel(arquivosDe(raiz, { excluir: /\.test\./ })), ["a/x.tsx", "b/w.ts", "z.ts"]);
    assert.deepEqual(rel(arquivosDe(raiz, { extensoes: /\.tsx$/, excluir: /\.test\./ })), ["a/x.tsx"]);
    assert.deepEqual(rel(arquivosDe(raiz, { extensoes: /\.css$/ })), ["a/y.css"]);
    assert.deepEqual(rel(arquivosDe(raiz, { pastasIgnoradas: [] })).includes("b/node_modules/n.ts"), true);
    assert.throws(() => [...arquivosDe(join(raiz, "nao-existe"))]);
  } finally {
    rmSync(raiz, { recursive: true, force: true });
  }
});

test("tira entende texto: aspas com // não escondem o código seguinte (caso do check-blob-url)", () => {
  assert.match(tira('"x // y"; URL.createObjectURL(b)'), /URL\.createObjectURL/);
});

test("tira preserva linhas e colunas: `<X a={b} />` não abre um regex que come a quebra de linha", () => {
  const src = 'const a = <X a={b} />;\nwindow.confirm("a/b");\n';
  const r = tira(src);
  assert.equal(r.length, src.length);
  assert.equal(r.split("\n").length, src.split("\n").length);
  assert.match(r.split("\n")[1], /window\.confirm/);
  const fecha = "<A>{x}</A>\nf(a/b)\n";
  assert.equal(tira(fecha), fecha);
  assert.equal(tira("x = /abc\ny").split("\n").length, 2);
});

test("tira preserva contagem de linhas e tamanho em todo o código real do web e do console", () => {
  const raiz = join(import.meta.dirname, "..", "..");
  let n = 0;
  for (const pasta of ["apps/web/src", "apps/console/src"]) {
    for (const f of arquivosDe(join(raiz, pasta))) {
      const src = readFileSync(f, "utf8");
      const r = tira(src);
      assert.equal(r.split("\n").length, src.split("\n").length, `linhas em ${relative(raiz, f)}`);
      assert.equal(r.length, src.length, `tamanho em ${relative(raiz, f)}`);
      n++;
    }
  }
  assert.ok(n > 100);
});

test("tira: divisão em JSX e barra depois de `}` ou `>` não são regex e o texto fica exato", () => {
  for (const src of [
    "<td>{e.usuarios} / {e.lojas}</td>\nwindow.confirm(1)\n",
    "{a} / {b} / c;\n",
    "<b>x</b> / <i>y</i>\n",
    "const r = a / b / c;\n",
  ]) assert.equal(tira(src), src);
});

test("tira: regex depois de `return` e `(` some; barra invertida no fim da linha não come a quebra", () => {
  assert.equal(tira("return /abc/.test(s)"), "return      .test(s)");
  assert.equal(tira("f(/a\\/b/g)"), "f(      g)");
  const src = "x = /abc\\\nfoo();\n";
  assert.equal(tira(src).split("\n").length, src.split("\n").length);
  assert.match(tira(src), /foo\(\)/);
});

test("tira: arquivo real sem comentário nem regex literal sai idêntico", () => {
  const raiz = join(import.meta.dirname, "..", "..");
  let n = 0;
  for (const pasta of ["apps/web/src", "apps/console/src"]) {
    for (const f of arquivosDe(join(raiz, pasta))) {
      const src = readFileSync(f, "utf8");
      if (/\/\/|\/\*/.test(src)) continue;
      const r = tira(src);
      if (r === src) { n++; continue; }
      // Só pode diferir onde há regex literal de verdade (`/.../` depois de `(`, `=`, `,`...): confira que cada linha igual é igual.
      const a = src.split("\n"), b = r.split("\n");
      for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) assert.match(a[i], /[(,=:[!&|?{;>]\s*\/[^/*]|\breturn\s+\//, `${relative(raiz, f)}:${i + 1} mudou sem regex: ${a[i]}`);
    }
  }
  assert.ok(n > 20);
});

test("tira: regex depois de `=>` some (arrow function), `}>` não", () => {
  assert.equal(tira("const f = (t) => /ab/.test(t)"), "const f = (t) =>     .test(t)");
});

test("tira com manterRegex: o literal de regex fica (flags também), e o resto segue como sem a opção", () => {
  const src = 'const re = /a\\/b/gi; x() // nota\nconst t = "/y/"; k(a / b)\n';
  const sem = tira(src);
  const com = tira(src, { manterRegex: true });
  assert.equal(com.length, src.length);
  assert.equal(com.length, sem.length);
  assert.equal(com.split("\n").length, src.split("\n").length);
  assert.equal(sem.split("\n").length, src.split("\n").length);
  // o literal (com a barra escapada e as flags) fica só na versão com a opção
  assert.match(com, /\/a\\\/b\/gi/);
  assert.doesNotMatch(sem, /a\\\/b/);
  // sem a opção, o literal vira espaços (mesmo tamanho) e o comentário some
  assert.equal(sem, "const re =       gi; x()        \nconst t = \"/y/\"; k(a / b)\n");
  // comentário some nos dois casos; texto entre aspas e divisão ficam nos dois
  for (const r of [sem, com]) {
    assert.doesNotMatch(r, /nota/);
    assert.match(r, /"\/y\/"/);
    assert.match(r, /k\(a \/ b\)/);
  }
});

test("tira com semTextos (ROB-59): o conteúdo dos textos vira espaços; aspas, tamanho e quebras de linha ficam", () => {
  const src = 'a(".catch(() => undefined)"); b(`x\n.catch(() => null)`); c(\'\\\'q\')\n';
  const sem = tira(src, { semTextos: true });
  assert.equal(sem.length, src.length);
  assert.equal(sem.split("\n").length, src.split("\n").length);
  assert.doesNotMatch(sem, /catch/);
  assert.match(sem, /a\(" +"\)/);
  // sem a opção, o texto continua como está
  assert.match(tira(src), /\.catch\(\(\) => undefined\)/);
});

test("tira com manterInterpolacao (QUAL-58): o `${…}` segue como código; o texto do template, inclusive aninhado, some", () => {
  const src = 'a(`hoje() ${b ? `hoje() ${c("hoje()")}` : d} \\${e} hoje()\nhoje()`); f();';
  const sem = tira(src, { semTextos: true, manterInterpolacao: true });
  assert.equal(sem.length, src.length);
  assert.equal(sem.split("\n").length, src.split("\n").length);
  assert.doesNotMatch(sem, /hoje|e}/);
  assert.match(sem, /\$\{b \? ` +\$\{c\(" +"\)\}` : d\}/);
  assert.match(sem, /; f\(\);$/);
});

test("argumentosDaChamada (QUAL-44): separa pela vírgula do nível da chamada, em várias linhas, com texto, template e aninhados", () => {
  const src = 'x(a, f(b, c), [1, 2], { k: 1, j: 2 }, "t, (u", `m ${p ? `q, ${r}` : "}"}, n`,\n  fim,\n)';
  const r = argumentosDaChamada(src, src.indexOf("("));
  assert.deepEqual(r.args.map((a) => a.texto.trim()), ["a", "f(b, c)", "[1, 2]", "{ k: 1, j: 2 }", '"t, (u"', '`m ${p ? `q, ${r}` : "}"}, n`', "fim"]);
  assert.equal(src[r.fim], ")");
  assert.equal(r.fim, src.length - 1);
  assert.equal(src.slice(r.args[0].ini, r.args[0].fim), "a");
});

test("argumentosDaChamada: sem argumentos, vírgula final e chamada que não fecha", () => {
  assert.deepEqual(argumentosDaChamada("f()", 1).args, []);
  assert.deepEqual(argumentosDaChamada("f(a,)", 1).args.map((a) => a.texto), ["a"]);
  assert.equal(argumentosDaChamada("f(a, g(b)", 1), null);
  // depois do `)` que fecha a chamada, nada entra
  const r = argumentosDaChamada("f(a) + g(b, c)", 1);
  assert.deepEqual(r.args.map((a) => a.texto), ["a"]);
  assert.equal(r.fim, 3);
});

test("fechaChave acha o `}` de um template com `${…}` que tem chaves e textos", () => {
  const src = 'if (x) { const s = `a ${ {k: "}"}.k } b`; y(); } z();';
  assert.equal(src[fechaChave(src, src.indexOf("{"))], "}");
  assert.equal(fechaChave(src, src.indexOf("{")), src.indexOf("} z"));
  assert.equal(fechaChave("{ a", 0), -1);
});
