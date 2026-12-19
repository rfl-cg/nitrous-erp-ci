// Testa o leitor de chunks do check-bundle.mjs (BND-02) com um index.html e chunks de mentira.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { randomBytes } from "node:crypto";
import { spawnSync } from "node:child_process";
import { jsIniciais, nomeDoChunk, grupoDoChunk, medirChunksDeRota, verificarSoDesce } from "../check-bundle.mjs";

const tetos = {
  grupos: {
    "mapa-lib": { teto_kb: 5, conteudo: ["maplibregl"] },
    mapa: { teto_kb: 5, nomes: ["Mapa"] },
    assistente: { teto_kb: 3, nomes: ["Assistente"] },
    grafico: { teto_kb: 2, nomes: ["Painel"] },
    comum: { teto_kb: 1 },
  },
  excecoes: { Grande: { teto_kb: 4, motivo: "teste" } },
};

// Bytes aleatórios quase não comprimem: o gzip fica perto do tamanho pedido.
const bytes = (n) => randomBytes(n).toString("base64").slice(0, n);

function montar() {
  const dist = mkdtempSync(join(tmpdir(), "bnd02-"));
  mkdirSync(join(dist, "assets"));
  writeFileSync(
    join(dist, "index.html"),
    '<html><head><script type="module" src="/assets/index-AAAAAAAA.js"></script>' +
      '<link rel="modulepreload" href="/assets/vendor-BBBBBBBB.js"><link rel="stylesheet" href="/assets/x.css"></head></html>',
  );
  const chunk = (nome, texto) => writeFileSync(join(dist, "assets", nome), texto);
  chunk("index-AAAAAAAA.js", bytes(20000));
  chunk("vendor-BBBBBBBB.js", bytes(20000));
  chunk("Painel-CCCCCCCC.js", bytes(1500)); // grafico, dentro do teto
  chunk("Assistente-DDDDDDDD.js", bytes(6000)); // assistente, acima de 3 KB
  chunk("Rota-EEEEEEEE.js", "/* maplibregl */" + bytes(2000)); // mapa por conteúdo
  chunk("Grande-FFFFFFFF.js", bytes(3000)); // exceção com teto 4
  chunk("Pequeno-GGGGGGGG.js", bytes(500)); // comum, dentro do teto
  chunk("Pequeno-GGGGGGGG.css", bytes(9000)); // não é JS
  return dist;
}

test("jsIniciais lê script module e modulepreload", () => {
  const html = readHtml();
  assert.deepEqual([...jsIniciais(html)].sort(), ["assets/index-AAAAAAAA.js", "assets/vendor-BBBBBBBB.js"]);
});
const readHtml = () =>
  '<script type="module" src="/assets/index-AAAAAAAA.js"></script><link rel="modulepreload" href="/assets/vendor-BBBBBBBB.js"><script src="/x.js"></script><link rel="stylesheet" href="/a.css">';

test("nomeDoChunk tira o hash", () => {
  assert.equal(nomeDoChunk("assets/Painel-BiSN_0na.js"), "Painel");
  assert.equal(nomeDoChunk("assets/Arrow-Left.es-CcF2KpnP.js"), "Arrow-Left.es");
});

test("nomeDoChunk com hífen dentro do hash", () => {
  assert.equal(nomeDoChunk("assets/Painel-Bi-N_0na.js"), "Painel");
});

test("verificarSoDesce: aceita igual ou menor; recusa teto maior e exceção nova ou maior", () => {
  const base = { grupos: { comum: { teto_kb: 24 }, mapa: { teto_kb: 9 } }, excecoes: { sentry: { teto_kb: 99 } } };
  assert.deepEqual(verificarSoDesce(base, structuredClone(base)), []);
  const desce = structuredClone(base);
  desce.grupos.comum.teto_kb = 20;
  assert.deepEqual(verificarSoDesce(base, desce), []);
  const sobe = structuredClone(base);
  sobe.grupos.comum.teto_kb = 25;
  sobe.excecoes.sentry.teto_kb = 100;
  sobe.excecoes.Novo = { teto_kb: 5 };
  assert.equal(verificarSoDesce(base, sobe).length, 3);
});

test("principal(): chunk acima do teto reprova; com BND_TETOS_AVISO só avisa", () => {
  const dist = montar();
  const roda = (env) =>
    spawnSync(process.execPath, [join(import.meta.dirname, "..", "check-bundle.mjs")], { env: { ...process.env, BND_DIST: dist, ...env }, encoding: "utf8" });
  try {
    writeFileSync(join(dist, "assets", "Grande2-HHHHHHHH.js"), bytes(40000)); // comum, muito acima do teto real
    const r = roda({});
    assert.equal(r.status, 1, r.stdout + r.stderr);
    assert.match(r.stderr, /Grande2/);
    const a = roda({ BND_TETOS_AVISO: "1" });
    assert.equal(a.status, 0, a.stdout + a.stderr);
    assert.match(a.stdout, /Os 10 maiores/);
    assert.match(a.stderr, /AVISO/);
  } finally {
    rmSync(dist, { recursive: true, force: true });
  }
});

test("grupoDoChunk: conteúdo vence nome; nome casa inteiro; padrão é comum", () => {
  assert.equal(grupoDoChunk("assets/Painel-CCCCCCCC.js", "", tetos), "grafico");
  assert.equal(grupoDoChunk("assets/PainelIA-CCCCCCCC.js", "", tetos), "comum"); // regex ancorada
  assert.equal(grupoDoChunk("assets/Painel-CCCCCCCC.js", "x maplibregl y", tetos), "mapa-lib");
  assert.equal(grupoDoChunk("assets/Outro-CCCCCCCC.js", "", tetos), "comum");
});

test("medirChunksDeRota ignora iniciais e CSS, ordena e marca quem passou do teto", () => {
  const dist = montar();
  try {
    const medidas = medirChunksDeRota(dist, new Set(["assets/index-AAAAAAAA.js", "assets/vendor-BBBBBBBB.js"]), tetos);
    assert.deepEqual(
      medidas.map((m) => m.arquivo).sort(),
      ["assets/Assistente-DDDDDDDD.js", "assets/Grande-FFFFFFFF.js", "assets/Painel-CCCCCCCC.js", "assets/Pequeno-GGGGGGGG.js", "assets/Rota-EEEEEEEE.js"],
    );
    assert.ok(medidas.every((m, i) => i === 0 || medidas[i - 1].gz >= m.gz));
    const por = Object.fromEntries(medidas.map((m) => [nomeDoChunk(m.arquivo), m]));
    assert.equal(por.Assistente.grupo, "assistente");
    assert.equal(por.Assistente.acima, true);
    assert.equal(por.Rota.grupo, "mapa-lib");
    assert.equal(por.Rota.acima, false);
    assert.equal(por.Painel.acima, false);
    assert.equal(por.Pequeno.acima, false);
    assert.equal(por.Grande.excecao, true);
    assert.equal(por.Grande.tetoKb, 4);
    assert.equal(por.Grande.acima, false); // 3 KB < 4 KB da exceção (e > 1 KB do grupo comum)
  } finally {
    rmSync(dist, { recursive: true, force: true });
  }
});
