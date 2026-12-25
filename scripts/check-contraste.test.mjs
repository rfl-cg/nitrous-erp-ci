import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { CSS, cor, medir, razao, reprovados, tokens } from "./check-contraste.mjs";

test("razão de contraste: preto e branco dão 21, a mesma cor dá 1", () => {
  assert.equal(razao([0, 0, 0], [255, 255, 255]).toFixed(0), "21");
  assert.equal(razao([9, 9, 9], [9, 9, 9]), 1);
});

test("os tokens seguem var() e o escuro herda o que não redefine", () => {
  const { claro, escuro } = tokens(':root, .cp-apr { --a: #fff; --b: var(--a); --c: #000; }\n[data-theme="dark"], :root:where([x]) { --a: #111111; }');
  assert.deepEqual(cor(claro, "--b"), [255, 255, 255]);
  assert.deepEqual(cor(escuro, "--b"), [17, 17, 17]);
  assert.deepEqual(cor(escuro, "--c"), [0, 0, 0]);
});

test("um par fraco reprova", () => {
  const linhas = [{ tema: "claro", a: "--x", b: "--y", minimo: 4.5, razao: 4.4 }, { tema: "escuro", a: "--x", b: "--y", minimo: 4.5, razao: 4.6 }];
  assert.equal(reprovados(linhas).length, 1);
});

test("texto e contorno dos dois temas passam", () => {
  const ruins = reprovados(medir(readFileSync(CSS, "utf8"))).map((l) => `${l.tema} ${l.a} sobre ${l.b}: ${l.razao.toFixed(2)} < ${l.minimo}`);
  assert.deepEqual(ruins, []);
});

test("o console da plataforma usa as mesmas cores do ERP (claro e escuro)", () => {
  const web = tokens(readFileSync(CSS, "utf8"));
  const css = readFileSync(new URL("../apps/console/src/console.css", import.meta.url), "utf8");
  const console_ = tokens(css.replace(":root {", ":root, .cp-apr {").replace('[data-theme="dark"] {', '[data-theme="dark"], :root:where(x) {'));
  for (const tema of ["claro", "escuro"]) {
    for (const nome of ["--bg", "--surface", "--surface-2", "--hover", "--selected", "--border", "--border-strong", "--text", "--text-2", "--text-3", "--success", "--warning", "--danger", "--info", "--accent", "--accent-hover", "--accent-text"]) {
      if (tema === "escuro" && nome === "--accent-hover") continue;
      assert.deepEqual(cor(console_[tema], nome), cor(web[tema], nome), `${tema} ${nome}`);
    }
  }
});
