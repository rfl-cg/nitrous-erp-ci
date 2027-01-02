import assert from "node:assert/strict";
import test from "node:test";
import { ApiError, createApi, ehProblema, lerProblema } from "@nitrous/api-client";
import { lerCorpoJson } from "@nitrous/api-client/src/corpo-json.ts";
import { lojasNomeadas } from "@nitrous/api-client/src/lojas-nomeadas.ts";
import { ServidorIndisponivel } from "@nitrous/api-client/src/renovar-sessao.ts";

const json = (corpo, status = 200, headers = {}) => new Response(JSON.stringify(corpo), { status, headers: { "Content-Type": "application/json", ...headers } });

test("lerProblema devolve o corpo RFC 9457", async () => {
  assert.deepEqual(await lerProblema(json({ title: "Erro", detail: "CNPJ inválido." }, 422)), { title: "Erro", detail: "CNPJ inválido." });
});

test("lerProblema devolve {} quando o corpo não é JSON, é vazio ou não é objeto", async () => {
  assert.deepEqual(await lerProblema(new Response("<html>", { status: 502 })), {});
  assert.deepEqual(await lerProblema(new Response(null, { status: 500 })), {});
  assert.deepEqual(await lerProblema(json(null, 500)), {});
  assert.deepEqual(await lerProblema(json("texto", 500)), {});
});

// Troca o fetch global e guarda a requisição feita.
async function comFetch(resposta, fn) {
  const original = globalThis.fetch;
  const chamadas = [];
  globalThis.fetch = async (req) => {
    chamadas.push({ url: req.url, method: req.method, auth: req.headers.get("Authorization"), form: req.body ? await req.formData().catch(() => null) : null });
    return typeof resposta === "function" ? resposta(chamadas.length) : resposta;
  };
  try {
    return await fn(chamadas);
  } finally {
    globalThis.fetch = original;
  }
}
const api = () => createApi({ baseUrl: "http://x.test", getToken: () => "tok", refresh: async () => null });

test("upload: campo padrão 'arquivo', campos extras antes do arquivo, token e resposta JSON", async () => {
  await comFetch(json({ ok: 1 }), async (chamadas) => {
    const r = await api().upload("/a/b", new File(["x"], "r.csv"), "arquivo", "POST", { campos: { conta_id: "c1" } });
    assert.deepEqual(r, { ok: 1 });
    const [c] = chamadas;
    assert.equal(c.url, "http://x.test/v1/a/b");
    assert.equal(c.auth, "Bearer tok");
    assert.deepEqual([...c.form.keys()], ["conta_id", "arquivo"]);
    assert.equal(c.form.get("arquivo").name, "r.csv");
  });
});

test("uploadVarios: um campo 'arquivos' por arquivo", async () => {
  await comFetch(json({ arquivos: 2 }), async (chamadas) => {
    await api().uploadVarios("/x", [new File(["1"], "a.xml"), new File(["2"], "b.xml")]);
    assert.deepEqual(chamadas[0].form.getAll("arquivos").map((f) => f.name), ["a.xml", "b.xml"]);
  });
});

test("upload: erro vira ApiError com a mensagem do detail; corpo que não é JSON vira 'Erro'", async () => {
  await comFetch(json({ detail: "Arquivo inválido." }, 422), async () => {
    await assert.rejects(api().upload("/x", new File(["x"], "a")), (e) => e instanceof ApiError && e.status === 422 && e.message === "Arquivo inválido.");
  });
  await comFetch(new Response("<html>", { status: 502 }), async () => {
    await assert.rejects(api().upload("/x", new File(["x"], "a")), (e) => e instanceof ApiError && e.status === 502 && e.message === "Erro");
  });
});

test("download: POST com corpo, nome do cabeçalho ou o padrão pedido", async () => {
  await comFetch(new Response("dados", { headers: { "Content-Disposition": "attachment; filename*=UTF-8''rel%C3%A1.xlsx" } }), async (chamadas) => {
    const r = await api().download("/exp", { a: 1 }, "relatorio.xlsx");
    assert.equal(r.nome, "relá.xlsx");
    assert.equal(chamadas[0].method, "POST");
  });
  await comFetch(() => new Response("dados"), async () => {
    assert.equal((await api().download("/exp", { a: 1 }, "relatorio.csv")).nome, "relatorio.csv");
    assert.equal((await api().download("/exp")).nome, "arquivo");
  });
});

test("ApiError.daResposta: Retry-After em segundos, em data HTTP e ausente", async () => {
  const e = await ApiError.daResposta(json({ detail: "Calma." }, 429, { "Retry-After": "7" }));
  assert.equal(e.status, 429);
  assert.equal(e.message, "Calma.");
  assert.equal(e.retryAfterS, 7);
  const data = new Date(Date.now() + 30_000).toUTCString();
  const d = await ApiError.daResposta(json({}, 503, { "Retry-After": data }));
  assert.ok(d.retryAfterS >= 28 && d.retryAfterS <= 31, String(d.retryAfterS));
  assert.equal((await ApiError.daResposta(json({ title: "Erro" }, 500))).retryAfterS, undefined);
  assert.deepEqual((await ApiError.daResposta(new Response("<html>", { status: 502 }))).problem, {});
});

test("ApiError.daResposta: requestId só em 5xx e 429, do corpo ou do cabeçalho (OBS-08)", async () => {
  assert.equal((await ApiError.daResposta(json({ title: "Erro", request_id: "abc123" }, 500))).requestId, "abc123");
  assert.equal((await ApiError.daResposta(json({ title: "Erro" }, 503, { "X-Request-Id": "hdr-9" }))).requestId, "hdr-9");
  assert.equal((await ApiError.daResposta(json({ title: "Muitas", request_id: "r429" }, 429))).requestId, "r429");
  assert.equal((await ApiError.daResposta(json({ title: "Erro" }, 500))).requestId, undefined, "sem id: sem código");
  assert.equal((await ApiError.daResposta(json({ detail: "CNPJ inválido", request_id: "x" }, 422, { "X-Request-Id": "y" }))).requestId, undefined, "validação não mostra código");
});

test("ApiError.daResposta: corpo já lido não lê a resposta de novo", async () => {
  const res = json({ detail: "da resposta" }, 422);
  const e = await ApiError.daResposta(res, { detail: "do chamador" });
  assert.equal(e.message, "do chamador");
  assert.equal(res.bodyUsed, false);
});

test("callBlob: devolve o Blob e a resposta; erro com corpo Blob JSON vira ApiError com o detail", async () => {
  const ok = new Response("pdf", { status: 200, headers: { "Content-Disposition": 'attachment; filename="a.pdf"' } });
  const r = await api().callBlob(Promise.resolve({ data: await ok.clone().blob(), response: ok }));
  assert.equal(await r.blob.text(), "pdf");
  assert.equal(r.response.status, 200);

  const resp = json({ detail: "Nenhum pedido." }, 422, { "Retry-After": "3" });
  const erro = new Blob([JSON.stringify({ detail: "Nenhum pedido." })], { type: "application/json" });
  await assert.rejects(api().callBlob(Promise.resolve({ error: erro, response: resp })), (e) => e instanceof ApiError && e.status === 422 && e.message === "Nenhum pedido." && e.retryAfterS === 3);
  await assert.rejects(api().callBlob(Promise.resolve({ error: new Blob(["<html>"]), response: new Response("x", { status: 500 }) })), (e) => e instanceof ApiError && e.status === 500 && e.message === "Erro");
});

test("ApiError.codigo (DUP-106): o que vem depois de /problemas/ no type, ou vazio", () => {
  assert.equal(new ApiError(409, { type: "/problemas/versao_desatualizada" }).codigo, "versao_desatualizada");
  assert.equal(new ApiError(422, { type: "/problemas/teto-ia", detail: "x" }).codigo, "teto-ia");
  assert.equal(new ApiError(500, { type: "about:blank" }).codigo, "");
  assert.equal(new ApiError(500, {}).codigo, "");
});

test("callTruncada: erro da API vira o mesmo ApiError do call; com sucesso lê o teto do X-Lista-Truncada", async () => {
  const erro = () => ({ error: { detail: "Sem permissão." }, response: json({ detail: "Sem permissão." }, 403, { "Retry-After": "2" }) });
  const doCall = await api().call(Promise.resolve(erro())).catch((e) => e);
  const daTruncada = await api().callTruncada(Promise.resolve(erro())).catch((e) => e);
  assert.ok(daTruncada instanceof ApiError);
  assert.deepEqual({ status: daTruncada.status, message: daTruncada.message, problem: daTruncada.problem, retryAfterS: daTruncada.retryAfterS }, { status: doCall.status, message: doCall.message, problem: doCall.problem, retryAfterS: doCall.retryAfterS });
  await assert.rejects(api().callTruncada(Promise.resolve({ response: new Response("<html>", { status: 502 }) })), (e) => e instanceof ApiError && e.status === 502 && e.message === "Erro");

  assert.deepEqual(await api().callTruncada(Promise.resolve({ data: [1, 2], response: json([1, 2], 200, { "X-Lista-Truncada": "500" }) })), { itens: [1, 2], truncada: 500 });
  assert.deepEqual(await api().callTruncada(Promise.resolve({ data: [1], response: json([1]) })), { itens: [1], truncada: null });
});

test("ApiError.codigo sem prefixo /problemas/ ou sem type é vazio (DUP-145)", () => {
  assert.equal(new ApiError(409, { type: "versao_desatualizada" }).codigo, "");
  assert.equal(new ApiError(409, { type: "/outro/x" }).codigo, "");
  assert.equal(new ApiError(409, { type: "/problemas/" }).codigo, "");
});

test("ApiError.ehProblema e ehProblema(unknown) comparam o código (DUP-145)", () => {
  const e = new ApiError(409, { type: "/problemas/versao_desatualizada" });
  assert.equal(e.ehProblema("versao_desatualizada"), true);
  assert.equal(e.ehProblema("outro"), false);
  assert.equal(ehProblema(e, "versao_desatualizada"), true);
  assert.equal(ehProblema(e, "outro"), false);
  // sem type: nunca casa, nem com código vazio
  const sem = new ApiError(500, {});
  assert.equal(sem.ehProblema(""), false);
  assert.equal(ehProblema(sem, ""), false);
  // unknown: não é ApiError, nunca casa
  for (const x of [null, undefined, "versao_desatualizada", { codigo: "x", problem: { type: "/problemas/x" } }, new Error("x")]) assert.equal(ehProblema(x, "x"), false);
});

// ROB-89: 2xx que não é JSON (portal de rede, proxy, balanceador) é «servidor indisponível», e não uma resposta `{}` nem um SyntaxError.
const html = (status = 200, headers = {}) => new Response("<html><body>Entrar na rede</body></html>", { status, headers: { "Content-Type": "text/html", ...headers } });
const indisponivel = (esperaS) => (e) => e instanceof ServidorIndisponivel && !e.rede && (esperaS === undefined || e.esperaS === esperaS);

test("lerCorpoJson: JSON válido (objeto, lista e valor de uma palavra só como null) volta como veio", async () => {
  assert.deepEqual(await lerCorpoJson(json({ linhas: 3 })), { linhas: 3 });
  assert.deepEqual(await lerCorpoJson(json([1, 2])), [1, 2]);
  assert.equal(await lerCorpoJson(json(null)), null);
  assert.equal(await lerCorpoJson(json(0)), 0);
  assert.equal(await lerCorpoJson(json("ok")), "ok");
});

test("lerCorpoJson: 200 com HTML lança ServidorIndisponivel com o Retry-After; sem o cabeçalho vale o padrão de 2 s", async () => {
  await assert.rejects(lerCorpoJson(html(200, { "Retry-After": "5" })), indisponivel(5));
  await assert.rejects(lerCorpoJson(html()), indisponivel(2));
  await assert.rejects(lerCorpoJson(html(200, { "Retry-After": "999" })), indisponivel(10));
});

test("lerCorpoJson: corpo vazio e 204 só passam com vazioOk (devolvem {})", async () => {
  assert.deepEqual(await lerCorpoJson(new Response(null, { status: 204 }), { vazioOk: true }), {});
  assert.deepEqual(await lerCorpoJson(new Response("", { status: 200 }), { vazioOk: true }), {});
  assert.deepEqual(await lerCorpoJson(new Response("  \n", { status: 200 }), { vazioOk: true }), {});
  await assert.rejects(lerCorpoJson(new Response("", { status: 200 })), indisponivel());
  await assert.rejects(lerCorpoJson(new Response(null, { status: 204 })), indisponivel());
  // vazioOk não perdoa HTML
  await assert.rejects(lerCorpoJson(html(), { vazioOk: true }), indisponivel());
});

test("lerCorpoJson: Content-Type JSON com o corpo cortado também lança ServidorIndisponivel", async () => {
  const cortado = new Response('{"linhas": [1, 2', { status: 200, headers: { "Content-Type": "application/json" } });
  await assert.rejects(lerCorpoJson(cortado), indisponivel());
  // corpo interrompido no meio da leitura
  const quebrado = new Response(new ReadableStream({ start: (c) => c.error(new TypeError("terminated")) }), { status: 200, headers: { "Content-Type": "application/json" } });
  await assert.rejects(lerCorpoJson(quebrado), indisponivel());
});

test("upload: 200 com HTML ou corpo vazio lança ServidorIndisponivel (e não devolve {} como se fosse a resposta)", async () => {
  await comFetch(html(200, { "Retry-After": "3" }), async () => {
    await assert.rejects(api().upload("/x", new File(["x"], "a.csv")), indisponivel(3));
  });
  await comFetch(() => new Response("", { status: 200 }), async () => {
    await assert.rejects(api().upload("/x", new File(["x"], "a.csv")), indisponivel());
    await assert.rejects(api().uploadVarios("/x", [new File(["x"], "a.xml")]), indisponivel());
  });
  // resposta boa continua igual
  await comFetch(() => json({ linhas: 4, ok: true }, 201), async () => {
    assert.deepEqual(await api().upload("/x", new File(["x"], "a.csv")), { linhas: 4, ok: true });
  });
});

test("call: SyntaxError do openapi-fetch (200 com HTML) vira ServidorIndisponivel; outros erros passam como estão", async () => {
  const cru = Promise.reject(new SyntaxError("Unexpected token '<', \"<html>\" is not valid JSON"));
  await assert.rejects(api().call(cru), indisponivel());
  await assert.rejects(api().callTruncada(Promise.reject(new SyntaxError("x"))), indisponivel());
  const rede = new TypeError("Failed to fetch");
  await assert.rejects(api().call(Promise.reject(rede)), (e) => e === rede);
  assert.deepEqual(await api().call(Promise.resolve({ data: { a: 1 }, response: json({ a: 1 }) })), { a: 1 });
});

test("call com o openapi-fetch de verdade: 200 com HTML (com e sem Content-Length) vira ServidorIndisponivel; JSON bom e 204 seguem iguais", async () => {
  const a = api();
  await comFetch(() => html(), async () => {
    await assert.rejects(a.call(a.client.GET("/x")), indisponivel());
  });
  await comFetch(() => html(200, { "Content-Length": "40" }), async () => {
    await assert.rejects(a.call(a.client.GET("/x")), indisponivel());
  });
  await comFetch(() => json({ id: "1" }), async () => {
    assert.deepEqual(await a.call(a.client.GET("/x")), { id: "1" });
  });
  await comFetch(() => new Response(null, { status: 204 }), async () => {
    assert.equal(await a.call(a.client.DELETE("/x")), undefined);
  });
});

// ROB-91: `callResposta` é o `call` que também devolve a resposta (quem lê o `X-Atualizado-Em`), com a mesma guarda do 2xx sem JSON.
test("callResposta: 200 devolve data e response; 200 com HTML vira ServidorIndisponivel; 422 vira ApiError", async () => {
  const a = api();
  await comFetch(() => json({ id: "1" }, 200, { "X-Atualizado-Em": "2026-12-10T10:00:00Z" }), async () => {
    const r = await a.callResposta(a.client.PUT("/x"));
    assert.deepEqual(r.data, { id: "1" });
    assert.equal(r.response.headers.get("X-Atualizado-Em"), "2026-12-10T10:00:00Z");
  });
  await comFetch(() => html(), async () => {
    await assert.rejects(a.callResposta(a.client.PUT("/x")), indisponivel());
  });
  await comFetch(() => new Response(JSON.stringify({ title: "Inválido", status: 422, detail: "Versão desatualizada." }), { status: 422, headers: { "Content-Type": "application/problem+json" } }), async () => {
    await assert.rejects(a.callResposta(a.client.DELETE("/x")), (e) => e instanceof ApiError && e.status === 422 && e.message === "Versão desatualizada.");
  });
  await comFetch(() => new Response(null, { status: 204, headers: { "X-Atualizado-Em": "v2" } }), async () => {
    const r = await a.callResposta(a.client.DELETE("/x"));
    assert.equal(r.data, undefined);
    assert.equal(r.response.headers.get("X-Atualizado-Em"), "v2");
  });
});

// ROB-92: o arquivo baixado de um 2xx que é a página HTML de um portal (ou vem vazio) não é o arquivo.
const pdf = (headers = {}) => new Response("%PDF-1.7 corpo", { status: 200, headers: { "Content-Type": "application/pdf", "Content-Disposition": 'attachment; filename="nota.pdf"', ...headers } });

test("download: 200 application/pdf devolve o Blob e o nome do cabeçalho", async () => {
  await comFetch(() => pdf(), async () => {
    const r = await api().download("/fiscal/notas/1/danfe/pdf", undefined, "padrao.pdf");
    assert.equal(await r.blob.text(), "%PDF-1.7 corpo");
    assert.equal(r.nome, "nota.pdf");
  });
  // tipos que as telas baixam hoje, sem tipo declarado ou genérico, continuam passando
  for (const tipo of ["application/xml", "text/csv; charset=utf-8", "application/zip", "application/octet-stream", "image/png", "text/plain"]) {
    await comFetch(() => new Response("conteudo", { status: 200, headers: { "Content-Type": tipo } }), async () => {
      assert.equal(await (await api().download("/x")).blob.text(), "conteudo");
    });
  }
});

test("download: 200 text/html lança ServidorIndisponivel (com o Retry-After quando houver), com ou sem charset e em maiúsculas", async () => {
  await comFetch(() => html(200, { "Retry-After": "5" }), async () => {
    await assert.rejects(api().download("/fiscal/notas-compras/1/xml"), indisponivel(5));
  });
  await comFetch(() => html(), async () => {
    await assert.rejects(api().download("/x"), indisponivel(2));
    await assert.rejects(api().download("/x", { ids: [1] }, "d.zip"), indisponivel(2)); // POST também
  });
  for (const tipo of ["text/html; charset=utf-8", "TEXT/HTML"]) {
    await comFetch(() => html(200, { "Content-Type": tipo }), async () => {
      await assert.rejects(api().download("/x"), indisponivel());
    });
  }
});

test("download: { html: true } deixa passar o HTML de quem o espera (DANFSe); o vazio continua recusado", async () => {
  await comFetch(() => html(200, { "Content-Type": "text/html; charset=utf-8" }), async () => {
    const r = await api().download("/fiscal/nfse/1/danfse", undefined, "danfse.html", { html: true });
    assert.match(await r.blob.text(), /Entrar na rede/);
  });
  await comFetch(() => new Response("", { status: 200, headers: { "Content-Type": "text/html" } }), async () => {
    await assert.rejects(api().download("/x", undefined, "d.html", { html: true }), indisponivel());
  });
});

test("download: 200 vazio (com ou sem tipo) e 204 lançam ServidorIndisponivel; um 422 continua ApiError", async () => {
  await comFetch(() => new Response("", { status: 200 }), async () => {
    await assert.rejects(api().download("/x"), indisponivel());
  });
  await comFetch(() => new Response(null, { status: 200, headers: { "Content-Type": "application/pdf" } }), async () => {
    await assert.rejects(api().download("/x"), indisponivel());
  });
  await comFetch(() => new Response(null, { status: 204 }), async () => {
    await assert.rejects(api().download("/x"), indisponivel());
  });
  await comFetch(() => json({ detail: "Nota não encontrada." }, 422), async () => {
    await assert.rejects(api().download("/x"), (e) => e instanceof ApiError && e.status === 422 && e.message === "Nota não encontrada.");
  });
  // um erro com corpo HTML (502 do proxy) segue sendo ApiError, como antes
  await comFetch(() => html(502), async () => {
    await assert.rejects(api().download("/x"), (e) => e instanceof ApiError && e.status === 502);
  });
});

test("callBlob: PDF passa; 200 text/html ou vazio lançam ServidorIndisponivel; { html: true } aceita o HTML; 422 segue ApiError", async () => {
  const doBlob = async (res) => ({ data: await res.clone().blob(), response: res });
  const ok = pdf();
  assert.equal(await (await api().callBlob(doBlob(ok))).blob.text(), "%PDF-1.7 corpo");
  await assert.rejects(api().callBlob(doBlob(html(200, { "Retry-After": "4" }))), indisponivel(4));
  await assert.rejects(api().callBlob(doBlob(new Response("", { status: 200, headers: { "Content-Type": "application/pdf" } }))), indisponivel());
  assert.match(await (await api().callBlob(doBlob(html()), { html: true })).blob.text(), /Entrar na rede/);
  await assert.rejects(api().callBlob(doBlob(new Response("", { status: 200 })), { html: true }), indisponivel());
  // 204: sem corpo (data indefinido) já era erro; segue ApiError
  await assert.rejects(api().callBlob(Promise.resolve({ response: new Response(null, { status: 204 }) })), (e) => e instanceof ApiError);
  const erro = new Blob([JSON.stringify({ detail: "Nenhum pedido." })], { type: "application/json" });
  await assert.rejects(api().callBlob(Promise.resolve({ error: erro, response: json({}, 422) })), (e) => e instanceof ApiError && e.status === 422 && e.message === "Nenhum pedido.");
});

test("TROCA-LOJA-63: as lojas citadas pela gravação saem da consulta e do corpo, sem confundir com texto digitado", () => {
  const url = "http://x.test/v1/fiscal/config";
  assert.deepEqual(lojasNomeadas(url, ""), []);
  assert.deepEqual(lojasNomeadas(url + "?loja_id=a&versao=1", ""), ["a"]);
  assert.deepEqual(lojasNomeadas(url, JSON.stringify({ loja_id: "a", itens: [{ loja_id: "b" }] })), ["a"]);
  assert.deepEqual(lojasNomeadas(url, JSON.stringify({ loja_origem_id: "a", loja_destino_id: "b" })), ["a"]);
  assert.deepEqual(lojasNomeadas(url, JSON.stringify({ padroes_por_loja: [{ loja_id: "b" }] })), []);
  assert.deepEqual(lojasNomeadas(url, JSON.stringify({ observacao: '"loja_id":"c"', loja_id: null, loja_id_destino: "d" })), []);
});
