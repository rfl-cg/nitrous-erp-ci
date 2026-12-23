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
