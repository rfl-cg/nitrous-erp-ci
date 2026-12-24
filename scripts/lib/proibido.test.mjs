// Testa o scripts/lib/proibido.mjs (QUAL-24). Rode: node --test scripts/lib/proibido.test.mjs
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { acharProibidos, varrerProibidos } from "./proibido.mjs";

const PADROES = [/\bproibido\s*\(/];

/** Cria uma raiz temporária com `src/` e os arquivos dados (caminho relativo -> texto). */
function raizCom(arquivos) {
  const raiz = mkdtempSync(join(tmpdir(), "proibido-"));
  for (const [rel, texto] of Object.entries(arquivos)) {
    mkdirSync(dirname(join(raiz, rel)), { recursive: true });
    writeFileSync(join(raiz, rel), texto);
  }
  return raiz;
}

test("acharProibidos: devolve as linhas (1-based) e ignora comentário", () => {
  assert.deepEqual(acharProibidos("const a = 1;\nproibido();", PADROES), [2]);
  assert.deepEqual(acharProibidos("// proibido()\n/* proibido() */\nconst a = 1;", PADROES), []);
  assert.deepEqual(acharProibidos("proibido();\nok();\nproibido ();", PADROES), [1, 3]);
  assert.deepEqual(acharProibidos("a();", []), []);
});

test("varrerProibidos: acha, respeita a exceção e pula *.test.*", () => {
  const raiz = raizCom({
    "src/ruim.ts": "const a = 1;\nproibido();\n",
    "src/sub/tambem.tsx": "proibido();\n",
    "src/permitido.ts": "proibido();\n",
    "src/ruim.test.ts": "proibido();\n",
    "src/bom.ts": "// proibido()\nconst b = 2;\n",
    "fora/ruim.ts": "proibido();\n",
  });
  try {
    const erros = varrerProibidos({ raiz, pasta: "src", padroes: PADROES, excecoes: { "src/permitido.ts": "motivo" }, mensagem: "não use proibido()" });
    assert.deepEqual(erros, ["src/ruim.ts:2: não use proibido()", "src/sub/tambem.tsx:1: não use proibido()"]);
  } finally {
    rmSync(raiz, { recursive: true, force: true });
  }
});

test("rodarProibido: sai com 1 e imprime os erros no stderr; sem achado imprime o ok e sai com 0", () => {
  const raiz = raizCom({ "src/ruim.ts": "proibido();\n" });
  const exec = join(raiz, "rodar.mjs");
  const proibido = join(dirname(fileURLToPath(import.meta.url)), "proibido.mjs");
  writeFileSync(exec, `import { rodarProibido } from ${JSON.stringify(proibido)};\nrodarProibido({ raiz: process.argv[2], pasta: "src", padroes: [/\\bproibido\\s*\\(/], mensagem: "não use", ok: "tudo certo" });\n`);
  try {
    const ruim = spawnSync(process.execPath, [exec, raiz], { encoding: "utf8" });
    assert.equal(ruim.status, 1);
    assert.equal(ruim.stderr, "src/ruim.ts:1: não use\n");
    assert.equal(ruim.stdout, "");

    writeFileSync(join(raiz, "src/ruim.ts"), "const a = 1;\n");
    const bom = spawnSync(process.execPath, [exec, raiz], { encoding: "utf8" });
    assert.equal(bom.status, 0);
    assert.equal(bom.stdout, "tudo certo\n");
    assert.equal(bom.stderr, "");
  } finally {
    rmSync(raiz, { recursive: true, force: true });
  }
});
