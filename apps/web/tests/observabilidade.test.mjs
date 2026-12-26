import assert from "node:assert/strict";
import test from "node:test";
import { carregarObservabilidade, relatosDisponiveis } from "../src/lib/observabilidade/iniciar.ts";

test("a DSN vazia nunca importa o SDK de observabilidade", async () => {
  let imports = 0;
  let urlConsultada;
  const consultar = async (url) => {
    urlConsultada = url;
    return Response.json({ dsn: "" });
  };
  await carregarObservabilidade(consultar, () => null, async () => {
    imports++;
    return { iniciar() {} };
  });
  assert.equal(urlConsultada, "/v1/publico/observabilidade");
  assert.equal(imports, 0);
  assert.equal(relatosDisponiveis(), false);
});

test("uma DSN configurada importa e inicializa o SDK", async () => {
  const config = { dsn: "https://chave@web.ingest.sentry.io/4" };
  let recebida;
  await carregarObservabilidade(async () => Response.json(config), () => null, async () => ({
    iniciar(dados) {
      recebida = dados;
      return () => "id-de-teste";
    },
  }));
  assert.deepEqual(recebida, config);
  assert.equal(relatosDisponiveis(), true);
});

test("antes do envio, limpa a transação e os spans", async () => {
  const { limparTransacao } = await import("../src/lib/observabilidade/limpeza.ts");
  const limpo = limparTransacao({
    type: "transaction",
    transaction: "/clientes/nome-privado",
    contexts: { trace: { trace_id: "trace", span_id: "pai", op: "navigation", data: { url: "privado" } }, app: { nome: "privado" } },
    request: { url: "/privado" },
    extra: { valor: "privado" },
    user: { email: "privado@nitrous.test" },
    tags: { url: "privado" },
    spans: [{
      trace_id: "trace", span_id: "filho", parent_span_id: "pai", op: "http.client",
      start_timestamp: 1, timestamp: 2, status: "ok", description: "GET /privado",
      data: { "http.url": "privado" }, tags: { documento: "privado" },
    }],
  }, { tenant_id: "empresa" });
  assert.deepEqual(limpo, {
    type: "transaction",
    transaction: "Navegação",
    tags: { tenant_id: "empresa" },
    contexts: { trace: { trace_id: "trace", span_id: "pai", op: "navigation" } },
    spans: [{
      trace_id: "trace", span_id: "filho", parent_span_id: "pai", op: "http.client",
      start_timestamp: 1, timestamp: 2, status: "ok", data: {},
    }],
  });
});

function ambienteFila(t) {
  const armazenamento = new Map();
  const janela = new EventTarget();
  let online = false;
  function simular(nome, valor) {
    const anterior = Object.getOwnPropertyDescriptor(globalThis, nome);
    Object.defineProperty(globalThis, nome, { configurable: true, value: valor });
    t.after(() => {
      if (anterior) Object.defineProperty(globalThis, nome, anterior);
      else delete globalThis[nome];
    });
  }
  simular("window", janela);
  simular("localStorage", {
    getItem: (chave) => armazenamento.get(chave) ?? null,
    setItem: (chave, valor) => armazenamento.set(chave, valor),
  });
  simular("navigator", { get onLine() { return online; } });
  return {
    armazenamento,
    async reconectar() {
      online = true;
      janela.dispatchEvent(new Event("online"));
      await new Promise(setImmediate);
    },
  };
}

test("a fila offline tem limite, evita duplicatas e mantém o relato após falha transitória", async (t) => {
  const { guardarRelato, iniciarFila } = await import("../src/lib/observabilidade/fila-relatos.ts");
  const { reconectar } = ambienteFila(t);
  const origem = { mensagem: "Erro ao salvar", tags: {} };
  for (let i = 0; i < 5; i++) assert.equal(await guardarRelato({ ...origem, id: String(i) }), true);
  assert.equal(await guardarRelato({ ...origem, id: "1" }), true);
  assert.equal(await guardarRelato({ ...origem, id: "6" }), false);
  const enviados = [];
  let falhar = true;
  iniciarFila(async ({ id }) => {
    if (falhar) throw new Error("indisponível");
    enviados.push(id);
  });
  assert.deepEqual(enviados, []);
  await reconectar();
  assert.deepEqual(enviados, []);
  falhar = false;
  await reconectar();
  assert.deepEqual(enviados, ["0", "1", "2", "3", "4"]);
  assert.equal(await guardarRelato({ ...origem, id: "6" }), true);
});

test("a fila descarta relatos vencidos, rejeitados ou sem tentativas e segue com os demais", async (t) => {
  const { guardarRelato, iniciarFila } = await import("../src/lib/observabilidade/fila-relatos.ts");
  const { armazenamento, reconectar } = ambienteFila(t);
  const chave = "nitrous:relatos-pendentes";
  const relato = { mensagem: "Erro ao salvar", tags: {} };
  armazenamento.set(chave, JSON.stringify([
    { ...relato, id: "vencido", guardadoEm: Date.now() - 7 * 24 * 60 * 60 * 1000, tentativas: 0 },
    { ...relato, id: "rejeitado" },
    { ...relato, id: "repetido" },
  ]));
  assert.equal(await guardarRelato({ ...relato, id: "válido" }), true);
  const tentativas = [];
  iniciarFila(async ({ id }) => {
    tentativas.push(id);
    if (id === "rejeitado") throw Object.assign(new Error("inválido"), { status: 400 });
    if (id === "repetido") {
      const status = tentativas.filter((item) => item === id).length % 2 ? 408 : 429;
      throw Object.assign(new Error("temporário"), { status });
    }
  });
  for (let n = 1; n <= 4; n++) {
    await reconectar();
    const pendentes = JSON.parse(armazenamento.get(chave));
    assert.deepEqual(pendentes.map(({ id }) => id), ["repetido", "válido"]);
    assert.equal(pendentes[0].tentativas, n);
  }
  await reconectar();
  assert.deepEqual(tentativas, ["rejeitado", ...Array(5).fill("repetido"), "válido"]);
  assert.deepEqual(JSON.parse(armazenamento.get(chave)), []);
});

test("a aba de suporte não grava nem envia a fila de quem atende", async (t) => {
  const { guardarRelato, iniciarFila } = await import("../src/lib/observabilidade/fila-relatos.ts");
  const { MARCA_SUPORTE } = await import("../src/lib/armazenamento.ts");
  const { armazenamento, reconectar } = ambienteFila(t);
  const chave = "nitrous:relatos-pendentes";
  const guardados = JSON.stringify([{ id: "de quem atende", mensagem: "Erro ao salvar", tags: {}, guardadoEm: Date.now(), tentativas: 0 }]);
  armazenamento.set(chave, guardados);
  const anterior = Object.getOwnPropertyDescriptor(globalThis, "sessionStorage");
  Object.defineProperty(globalThis, "sessionStorage", { configurable: true, value: { getItem: (k) => (k === MARCA_SUPORTE ? "{}" : null) } });
  t.after(() => {
    if (anterior) Object.defineProperty(globalThis, "sessionStorage", anterior);
    else delete globalThis.sessionStorage;
  });
  const enviados = [];
  iniciarFila(async ({ id }) => enviados.push(id));
  await reconectar();
  assert.deepEqual(enviados, []);
  assert.equal(await guardarRelato({ id: "da aba de suporte", mensagem: "x", tags: {} }), false);
  assert.equal(armazenamento.get(chave), guardados);
});

const excecao = (type, value, ...arquivos) => ({ type, value, stacktrace: { frames: arquivos.map((filename) => ({ filename })) } });
const nosso = "https://erp.nitrous.test/assets/index-abc123.js";
const extensao = "chrome-extension://abcdef/conteudo.js";

test("extensão do navegador e rede que caiu não viram evento", async () => {
  const { ehRuido } = await import("../src/lib/observabilidade/limpeza.ts");
  for (const valores of [
    [excecao("TypeError", "x is undefined", nosso, extensao)],
    [excecao("Error", "x", "moz-extension://abc/x.js", "<anonymous>")],
    [excecao("Error", "Failed to fetch dynamically imported module: safari-web-extension://abc/x.js")],
    [excecao("TypeError", "Failed to fetch", nosso)],
    [excecao("TypeError", "Failed to fetch (erp.nitrous.test)", nosso)],
    [excecao("TypeError", "Load failed")],
    [excecao("TypeError", "NetworkError when attempting to fetch resource.")],
    [excecao("Error", "ResizeObserver loop limit exceeded")],
  ]) assert.equal(ehRuido(valores), true, JSON.stringify(valores));
});

test("erro de verdade do nosso pacote continua chegando", async () => {
  const { ehRuido } = await import("../src/lib/observabilidade/limpeza.ts");
  for (const valores of [
    undefined,
    [excecao("TypeError", "Cannot read properties of undefined (reading 'id')", nosso)],
    // a extensão só embrulhou a chamada: o erro nasceu no nosso código
    [excecao("TypeError", "x is undefined", extensao, nosso)],
    [excecao("TypeError", "Failed to fetch dynamically imported module: https://erp.nitrous.test/assets/tela.js", nosso)],
    [excecao("RangeError", "Load failed", nosso)],
    // só o erro lançado conta, não a causa encadeada antes dele
    [excecao("TypeError", "Failed to fetch"), excecao("Error", "não foi possível salvar", nosso)],
  ]) assert.equal(ehRuido(valores), false, JSON.stringify(valores));
});

test("a falha de rede da lista do servidor é a mesma que o navegador descarta", async () => {
  const { ehRuido } = await import("../src/lib/observabilidade/limpeza.ts");
  const { readFile } = await import("node:fs/promises");
  const { regras } = JSON.parse(await readFile(new URL("../../../api/internal/plataforma/sentry-ignorar.json", import.meta.url), "utf8"));
  const titulos = regras.filter((r) => r.motivo.startsWith("Falha de rede") || r.motivo.startsWith("ResizeObserver")).map((r) => new RegExp(r.titulo));
  assert.equal(titulos.length, 2);
  for (const mensagem of ["Failed to fetch", "Load failed", "NetworkError when attempting to fetch resource.",
    "ResizeObserver loop limit exceeded", "ResizeObserver loop completed with undelivered notifications."]) {
    assert.ok(titulos.some((re) => re.test(mensagem)), mensagem);
    assert.equal(ehRuido([excecao("TypeError", mensagem, nosso)]), true, mensagem);
  }
});

test("no lugar do usuário vai só o id", async () => {
  const { identificar } = await import("../src/lib/observabilidade/limpeza.ts");
  const evento = { user: { email: "privado@nitrous.test", ip_address: "{{auto}}" }, tags: { url: "privado" } };
  identificar(evento, { usuario_id: "u1", tenant_id: "e1" }, { pedido: "p1" });
  assert.deepEqual(evento, { user: { id: "u1" }, tags: { usuario_id: "u1", tenant_id: "e1", pedido: "p1" } });
  identificar(evento, {});
  assert.deepEqual(evento, { tags: {} });
});

