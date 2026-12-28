import assert from "node:assert/strict";
import test from "node:test";

import { chamar, entrar, msgErro, onSessao, renovar, ServidorIndisponivel, verificarCodigo } from "../src/api.ts";

// ROB-45: o console do dono segue a regra do ERP (ROB-06). Servidor indisponível ou rede caída na renovação NÃO encerra a sessão;
// só a recusa (401 e afins) descarta o token e avisa a tela.

const json = (status, corpo, headers = {}) => new Response(corpo === undefined ? null : JSON.stringify(corpo), { status, headers: { "Content-Type": "application/json", ...headers } });

/** Troca o `fetch` global: `refresh` responde o POST /v1/auth/refresh; o resto devolve 401. Guarda o Authorization de cada chamada. */
function fetchFalso(refresh) {
  const auth = [];
  globalThis.fetch = async (url, init = {}) => {
    if (url === "/v1/auth/login") return json(200, { access_token: "t1" });
    if (url === "/v1/auth/refresh") return refresh();
    auth.push(init.headers?.Authorization ?? null);
    return json(401, { detail: "token recusado" });
  };
  return auth;
}

async function comSessao(refresh) {
  fetchFalso(() => json(500, {}));
  await entrar("dono@nitrous.test", "x");
  let avisos = 0;
  const parar = onSessao(() => avisos++);
  const auth = fetchFalso(refresh);
  return { auth, avisos: () => avisos, parar };
}

test("refresh 503: lança ServidorIndisponivel, mantém o token e não avisa", async () => {
  const s = await comSessao(() => json(503, { detail: "fora" }, { "Retry-After": "4" }));
  await assert.rejects(chamar("GET", "/plataforma/eu"), (e) => e instanceof ServidorIndisponivel && e.esperaS === 4 && !e.rede);
  assert.equal(s.avisos(), 0);
  await assert.rejects(chamar("GET", "/plataforma/eu"), ServidorIndisponivel);
  assert.deepEqual(s.auth, ["Bearer t1", "Bearer t1"]);
  s.parar();
});

test("refresh 429 com Retry-After em data HTTP: espera lida e limitada a 10 s", async () => {
  const daqui = new Date(Date.now() + 60_000).toUTCString();
  const s = await comSessao(() => json(429, {}, { "Retry-After": daqui }));
  await assert.rejects(chamar("GET", "/x"), (e) => e instanceof ServidorIndisponivel && e.esperaS === 10);
  assert.equal(s.avisos(), 0);
  s.parar();
});

test("refresh com fetch que lança (rede caída): mantém o token e não avisa", async () => {
  const s = await comSessao(() => {
    throw new TypeError("Failed to fetch");
  });
  await assert.rejects(chamar("GET", "/x"), (e) => e instanceof ServidorIndisponivel && e.rede);
  assert.equal(s.avisos(), 0);
  await assert.rejects(chamar("GET", "/x"), ServidorIndisponivel);
  assert.deepEqual(s.auth, ["Bearer t1", "Bearer t1"]);
  s.parar();
});

test("refresh 401: descarta o token e avisa a tela (como antes)", async () => {
  const s = await comSessao(() => json(401, { detail: "sessão expirada" }));
  await assert.rejects(chamar("GET", "/x"), (e) => e.status === 401);
  assert.equal(s.avisos(), 1);
  await assert.rejects(chamar("GET", "/x"));
  assert.deepEqual(s.auth, ["Bearer t1", null]);
  s.parar();
});

test("refresh 200: renova e repete a chamada com o token novo", async () => {
  fetchFalso(() => json(200, { access_token: "t2" }));
  assert.equal(await renovar(), true);
  const auth = fetchFalso(() => json(503, {}));
  await assert.rejects(chamar("GET", "/x"), ServidorIndisponivel);
  assert.deepEqual(auth, ["Bearer t2"]);
});

test("renovações simultâneas dividem a mesma ida ao servidor", async () => {
  let idas = 0;
  fetchFalso(async () => {
    idas++;
    await new Promise((r) => setTimeout(r, 5));
    return json(200, { access_token: "t3" });
  });
  assert.deepEqual(await Promise.all([renovar(), renovar()]), [true, true]);
  assert.equal(idas, 1);
});

// ROB-88: 2xx da renovação sem JSON ou sem access_token não encerra a sessão: é «servidor indisponível» e o token anterior fica.
for (const [nome, resposta] of [
  ["HTML de portal de rede", () => new Response("<html>login do hotel</html>", { status: 200, headers: { "Content-Type": "text/html" } })],
  ["JSON sem access_token", () => json(200, {})],
  ["access_token vazio", () => json(200, { access_token: "" })],
  ["corpo vazio", () => new Response(null, { status: 200 })],
]) {
  test(`refresh 200 com ${nome}: ServidorIndisponivel, mantém o token e não avisa`, async () => {
    const s = await comSessao(resposta);
    await assert.rejects(chamar("GET", "/x"), (e) => e instanceof ServidorIndisponivel && !e.rede);
    assert.equal(s.avisos(), 0);
    await assert.rejects(chamar("GET", "/x"), ServidorIndisponivel);
    assert.deepEqual(s.auth, ["Bearer t1", "Bearer t1"]);
    s.parar();
  });
}

test("refresh 200 com Retry-After: a espera sugerida vai no erro", async () => {
  const s = await comSessao(() => new Response("<html>", { status: 200, headers: { "Retry-After": "3" } }));
  await assert.rejects(chamar("GET", "/x"), (e) => e instanceof ServidorIndisponivel && e.esperaS === 3);
  s.parar();
});

test("entrar e verificarCodigo com 200 que não é JSON: erro comum (a tela mostra a mensagem de falha), sem SyntaxError", async () => {
  globalThis.fetch = async () => new Response("<html>portal</html>", { status: 200, headers: { "Content-Type": "text/html" } });
  await assert.rejects(entrar("dono@nitrous.test", "x"), (e) => e instanceof Error && !(e instanceof SyntaxError));
  await assert.rejects(verificarCodigo("d", "123456"), (e) => e instanceof Error && !(e instanceof SyntaxError));
  assert.equal(msgErro(await entrar("dono@nitrous.test", "x").catch((e) => e), "Não foi possível entrar. Tente de novo."), "Não foi possível entrar. Tente de novo.");
  globalThis.fetch = async () => json(200, {});
  await assert.rejects(entrar("dono@nitrous.test", "x"), (e) => e instanceof Error);
});

// ROB-89: o 2xx de qualquer chamada do console que não é JSON (portal de rede, proxy) é «servidor indisponível», e não um SyntaxError na tela.
test("chamar: 200 com HTML ou corpo vazio lança ServidorIndisponivel; JSON e 204 seguem como antes", async () => {
  const html = () => new Response("<html>Entrar na rede</html>", { status: 200, headers: { "Content-Type": "text/html", "Retry-After": "6" } });
  globalThis.fetch = async () => html();
  await assert.rejects(chamar("GET", "/plataforma/eu"), (e) => e instanceof ServidorIndisponivel && e.esperaS === 6 && !e.rede && msgErro(e, "padrão") === e.message);
  globalThis.fetch = async () => new Response("", { status: 200 });
  await assert.rejects(chamar("GET", "/plataforma/eu"), ServidorIndisponivel);
  globalThis.fetch = async () => json(200, { id: "e1" });
  assert.deepEqual(await chamar("GET", "/plataforma/eu"), { id: "e1" });
  globalThis.fetch = async () => json(200, null);
  assert.equal(await chamar("GET", "/plataforma/eu"), null);
  globalThis.fetch = async () => new Response(null, { status: 204 });
  assert.equal(await chamar("DELETE", "/plataforma/x"), undefined);
});
