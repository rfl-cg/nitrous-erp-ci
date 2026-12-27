import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import test, { after } from "node:test";
import { carregar, instalarIndexedDB } from "./offline-ambiente.mjs";

// ROB-104: as subidas da fila do campo que não esperam pela promessa. Uma rodada (`processar`) REJEITA se o enviador lança; o `void` solto
// virava «unhandled rejection» sem aviso, e `processar()` sem enviador mandava o pedido e a contagem como HTTP cru. Aqui: a falha vira aviso
// (exceto só de rede) e nenhuma rejeição fica solta; e, lendo os fontes, nenhuma subida das telas do campo esquece o `enviadorCampo`.
// O `fila-campo.ts` puxa React e telas (não carrega no Node): o contrato dele é conferido pelo texto, o resto roda o código de produção.

Object.defineProperty(globalThis.navigator, "onLine", { configurable: true, get: () => true });
const idb = instalarIndexedDB();
const { filaCampo } = await carregar("lib/offline/fila.ts");
const { msgFalhaDaSubida, avisarFalhaDaSubida } = await carregar("lib/offline/envio.ts");
const { marcarOk } = await carregar("lib/offline/rede.ts");
const { ApiError } = await import("@nitrous/api-client");
after(() => {
  marcarOk();
  idb.desinstalar();
});

const soltas = [];
process.on("unhandledRejection", (r) => soltas.push(r));
const proximoTurno = () => new Promise((r) => setTimeout(r, 20));

let n = 0;
const dono = () => ({ user_id: `u-${++n}`, loja_id: `l-${n}` });

async function comItem(e, tipo) {
  const f = filaCampo(e);
  await f.enfileirar({ tipo, metodo: "POST", caminho: `/${tipo}`, corpo: {}, idempotency_key: `k-${tipo}-${n}` });
  return f;
}

test("o enviador que lança rejeita a rodada; o .catch do aviso trata e nenhuma rejeição fica solta", async () => {
  const e = dono();
  const f = await comItem(e, "contagem");
  const avisos = [];
  const quebra = async () => { throw new ApiError(500, { detail: "Erro interno no servidor." }); };
  void f.processar(quebra).catch((x) => avisarFalhaDaSubida(x, (m, t) => avisos.push([m, t])));
  await proximoTurno();
  assert.deepEqual(avisos, [["Erro interno no servidor.", "erro"]]);
  assert.deepEqual(soltas, []);
  assert.equal((await f.listar()).length, 1, "o item continua guardado no aparelho");
});

test("a falha só de rede não avisa (a fila repete sozinha); qualquer outra falha avisa", () => {
  assert.equal(msgFalhaDaSubida(new TypeError("Failed to fetch")), null);
  const avisos = [];
  avisarFalhaDaSubida(new TypeError("Failed to fetch"), (m) => avisos.push(m));
  assert.deepEqual(avisos, []);
  assert.equal(msgFalhaDaSubida(new Error("x is undefined")), "Não foi possível enviar agora. O que está guardado no aparelho continua lá.");
  assert.equal(msgFalhaDaSubida(new ApiError(422, { detail: "Quantidade inválida." })), "Quantidade inválida.");
});

test("a rodada entrega cada item, pelo tipo, ao enviador que recebeu (pedido, contagem, cliente)", async () => {
  const e = dono();
  const f = await comItem(e, "cliente");
  await f.enfileirar({ tipo: "pedido", metodo: "POST", caminho: "/orcamentos", corpo: {}, idempotency_key: "k-p" });
  await f.enfileirar({ tipo: "contagem", metodo: "POST", caminho: "/contagem", corpo: {}, idempotency_key: "k-c" });
  const vistos = [];
  const r = await f.processar(async (item) => { vistos.push(item.tipo); return { ok: true }; });
  assert.deepEqual(vistos, ["cliente", "pedido", "contagem"]);
  assert.equal(r.enviados, 3);
  assert.deepEqual(soltas, []);
});

// ---- contrato pelo texto dos fontes ----------------------------------------------------------------------------------------------------

const src = (rel) => readFileSync(new URL(`../src/${rel}`, import.meta.url), "utf8");
const semComentario = (t) => t.replace(/\/\*[\s\S]*?\*\//g, "").replace(/\/\/.*$/gm, "");

test("subirFilaDoCampo sobe sempre com o enviadorCampo e devolve a promessa (sem void dentro)", () => {
  const t = semComentario(src("pages/campo/fila-campo.ts"));
  const corpo = t.match(/export const subirFilaDoCampo = async \(e: Escopo\): Promise<void> => \{([\s\S]*?)\n\};/)?.[1];
  assert.ok(corpo, "subirFilaDoCampo existe com a assinatura combinada");
  assert.match(corpo, /await filaCampo\(e\)\.processar\(enviadorCampo\(e\)\)/);
  assert.doesNotMatch(corpo, /\bvoid\b/);
});

test("nenhum .processar() sem enviador e nenhum `void …processar(` em pages/campo (o motor.ts e os testes ficam de fora)", () => {
  const pasta = new URL("../src/pages/campo/", import.meta.url);
  const arquivos = readdirSync(pasta).filter((a) => /\.(ts|tsx)$/.test(a));
  assert.ok(arquivos.length > 10);
  for (const a of arquivos) {
    const t = semComentario(readFileSync(new URL(a, pasta), "utf8"));
    assert.doesNotMatch(t, /\.processar\(\s*\)/, `${a}: .processar() sem enviador`);
    assert.doesNotMatch(t, /\bvoid\b[^;\n]*\.processar\(/, `${a}: void …processar( solto`);
  }
});

test("as telas do campo que sobem a fila usam subirFilaDoCampo e avisam a falha", () => {
  for (const a of ["Contagem.tsx", "Prospeccao.tsx"]) {
    const t = semComentario(src(`pages/campo/${a}`));
    assert.match(t, /subirFilaDoCampo\(escopo\)\.catch\(\(x\) => avisarFalhaDaSubida\(x, toast\)\)/, a);
  }
  const f = semComentario(src("pages/campo/fila-campo.ts"));
  assert.equal((f.match(/await subirFilaDoCampo\(e\)/g) ?? []).length, 2, "usarCadastroExistente e criarClienteMesmoAssim deixam a falha subir");
});
