// Testa o leitor de chunks do check-bundle.mjs (BND-02) com um index.html e chunks de mentira.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { randomBytes } from "node:crypto";
import { spawnSync } from "node:child_process";
import { jsIniciais, nomeDoChunk, grupoDoChunk, medirChunksDeRota, verificarSoDesce, lerMapaDeEntradas, importsForaDaLista, estaticosForaDaLista, MAX_ARQUIVOS_INICIAIS } from "../check-bundle.mjs";

const tetos = {
  grupos: {
    "mapa-lib": { teto_kb: 5, conteudo: ["maplibregl"] },
    mapa: { teto_kb: 5, caminhos: ["src/ui/Mapa\\.tsx"] },
    assistente: { teto_kb: 3, caminhos: ["src/ui/Assistente\\.tsx"] },
    grafico: { teto_kb: 2, caminhos: ["src/painel/Painel\\.tsx", "src/pages/precos/RankingItem\\.tsx"] },
    comum: { teto_kb: 1 },
  },
  excecoes: { Grande: { teto_kb: 4, motivo: "teste" } },
};

// Bytes aleatórios quase não comprimem: o gzip fica perto do tamanho pedido.
const bytes = (n) => randomBytes(n).toString("base64").slice(0, n);

// Mapa privado que o vite build grava em <dist>-sentry/chunks-entradas.json.
const mapaDe = {
  "assets/Painel-CCCCCCCC.js": { entrada: "src/painel/Painel.tsx", modulos: [] },
  "assets/Assistente-DDDDDDDD.js": { entrada: "src/ui/Assistente.tsx", modulos: [] },
  "assets/Rota-EEEEEEEE.js": { entrada: "src/pages/campo/Rota.tsx", modulos: [] },
  "assets/Grande-FFFFFFFF.js": { entrada: "src/pages/x/Grande.tsx", modulos: [] },
  "assets/Pequeno-GGGGGGGG.js": { entrada: "src/pages/x/Pequeno.tsx", modulos: [] },
};
const gravarMapa = (dist, mapa = mapaDe) => {
  mkdirSync(`${dist}-sentry`, { recursive: true });
  writeFileSync(join(`${dist}-sentry`, "chunks-entradas.json"), JSON.stringify(mapa));
};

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
  gravarMapa(dist);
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

test("principal(): chunk acima do teto reprova, e BND_TETOS_AVISO não afrouxa mais (QUAL-22)", () => {
  const dist = montar();
  const roda = (env) =>
    spawnSync(process.execPath, [join(import.meta.dirname, "..", "check-bundle.mjs")], { env: { ...process.env, BND_DIST: dist, ...env }, encoding: "utf8" });
  try {
    writeFileSync(join(dist, "assets", "Grande2-HHHHHHHH.js"), bytes(40000)); // comum, muito acima do teto real
    gravarMapa(dist, { ...mapaDe, "assets/Grande2-HHHHHHHH.js": { entrada: "src/pages/x/Grande2.tsx", modulos: [] } });
    const r = roda({});
    assert.equal(r.status, 1, r.stdout + r.stderr);
    assert.match(r.stderr, /Grande2/);
    assert.match(r.stdout, /Os 10 maiores/);
    const a = roda({ BND_TETOS_AVISO: "1" });
    assert.equal(a.status, 1, a.stdout + a.stderr);
  } finally {
    rmSync(dist, { recursive: true, force: true });
    rmSync(`${dist}-sentry`, { recursive: true, force: true });
  }
});

test("grupoDoChunk: conteúdo vence caminho; o caminho casa inteiro, pela entrada; padrão é comum", () => {
  const info = (entrada, modulos = []) => ({ entrada, modulos });
  assert.equal(grupoDoChunk("", info("src/painel/Painel.tsx"), tetos), "grafico");
  assert.equal(grupoDoChunk("", info("src/assistente-ia/PainelIA.tsx"), tetos), "comum"); // regex ancorada: não casa «Painel» dentro de outro nome
  assert.equal(grupoDoChunk("x maplibregl y", info("src/painel/Painel.tsx"), tetos), "mapa-lib");
  assert.equal(grupoDoChunk("", info("src/pages/x/Outro.tsx"), tetos), "comum");
  assert.equal(grupoDoChunk("", undefined, tetos), "comum");
});

test("grupoDoChunk: o mesmo nome de arquivo em pastas diferentes cai em grupos diferentes (chunk renomeado pelo Vite)", () => {
  // Dois «Mapa» com hash diferente: só o de src/ui é do grupo mapa; o nome do arquivo não decide nada.
  assert.equal(grupoDoChunk("", { entrada: "src/ui/Mapa.tsx", modulos: [] }, tetos), "mapa");
  assert.equal(grupoDoChunk("", { entrada: "src/pages/canais/Mapa.tsx", modulos: [] }, tetos), "comum");
});

test("grupoDoChunk: chunk compartilhado (sem entrada) casa por qualquer um dos maiores módulos", () => {
  assert.equal(grupoDoChunk("", { entrada: null, modulos: ["src/pages/precos/EnviarEncarte.tsx", "src/pages/precos/RankingItem.tsx"] }, tetos), "grafico");
  assert.equal(grupoDoChunk("", { entrada: null, modulos: ["src/pages/precos/EnviarEncarte.tsx"] }, tetos), "comum");
});

test("lerMapaDeEntradas: devolve o mapa gravado ao lado do dist e null quando falta", () => {
  const dist = montar();
  try {
    assert.equal(lerMapaDeEntradas(dist)["assets/Painel-CCCCCCCC.js"].entrada, "src/painel/Painel.tsx");
    rmSync(`${dist}-sentry`, { recursive: true, force: true });
    assert.equal(lerMapaDeEntradas(dist), null);
  } finally {
    rmSync(dist, { recursive: true, force: true });
  }
});

test("principal(): sem o mapa de entradas reprova e manda rodar o build", () => {
  const dist = montar();
  try {
    rmSync(`${dist}-sentry`, { recursive: true, force: true });
    const r = spawnSync(process.execPath, [join(import.meta.dirname, "..", "check-bundle.mjs")], { env: { ...process.env, BND_DIST: dist }, encoding: "utf8" });
    assert.equal(r.status, 1, r.stdout + r.stderr);
    assert.match(r.stderr, /mapa de entradas dos chunks/);
  } finally {
    rmSync(dist, { recursive: true, force: true });
  }
});

test("principal(): mapa velho (chunk que o mapa não conhece) reprova", () => {
  const dist = montar();
  try {
    gravarMapa(dist, { "assets/Painel-CCCCCCCC.js": mapaDe["assets/Painel-CCCCCCCC.js"] });
    const r = spawnSync(process.execPath, [join(import.meta.dirname, "..", "check-bundle.mjs")], { env: { ...process.env, BND_DIST: dist }, encoding: "utf8" });
    assert.equal(r.status, 1, r.stdout + r.stderr);
    assert.match(r.stderr, /não conhece/);
  } finally {
    rmSync(dist, { recursive: true, force: true });
  }
});

test("medirChunksDeRota ignora iniciais e CSS, ordena e marca quem passou do teto", () => {
  const dist = montar();
  try {
    const medidas = medirChunksDeRota(dist, new Set(["assets/index-AAAAAAAA.js", "assets/vendor-BBBBBBBB.js"]), tetos, lerMapaDeEntradas(dist));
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
    rmSync(`${dist}-sentry`, { recursive: true, force: true });
  }
});

test("importsForaDaLista: tela da casca importada direto no roteador reprova; pública e telas-app passam (BND-03)", () => {
  assert.deepEqual(importsForaDaLista('lazyRouteComponent(() => import("./pages/OAuth"), "X"); () => import("./telas-app")'), []);
  assert.deepEqual(importsForaDaLista('lazyRouteComponent(() => import("./pages/vendas/Form"), "PedidoForm")'), ["./pages/vendas/Form"]);
});

test("estaticosForaDaLista: tela importada de forma estática no roteador reprova; tipo e os da primeira tela passam (BND-03)", () => {
  assert.deepEqual(estaticosForaDaLista('import { Login } from "./pages/Auth";\nimport type { X } from "./pages/cadastros/comum";\nimport { session } from "./lib/session";'), []);
  assert.deepEqual(estaticosForaDaLista('import {\n  PedidoForm,\n} from "./pages/vendas/Form";\nimport "./painel/Painel";'), ["./pages/vendas/Form", "./painel/Painel"]);
});

test("principal(): JS inicial espalhado em arquivos demais reprova (BND-03)", () => {
  const dist = montar();
  try {
    const nomes = Array.from({ length: MAX_ARQUIVOS_INICIAIS + 1 }, (_, i) => `p${i}-AAAAAAAA.js`);
    for (const n of nomes) writeFileSync(join(dist, "assets", n), "0");
    writeFileSync(join(dist, "index.html"), nomes.map((n) => `<script type="module" src="/assets/${n}"></script>`).join(""));
    const r = spawnSync(process.execPath, [join(import.meta.dirname, "..", "check-bundle.mjs")], { env: { ...process.env, BND_DIST: dist }, encoding: "utf8" });
    assert.equal(r.status, 1, r.stdout + r.stderr);
    assert.match(r.stderr, /arquivos \(máximo/);
  } finally {
    rmSync(dist, { recursive: true, force: true });
    rmSync(`${dist}-sentry`, { recursive: true, force: true });
  }
});
