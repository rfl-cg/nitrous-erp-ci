import assert from "node:assert/strict";
import test from "node:test";
import { ApiError, criarClientePublico } from "@nitrous/api-client";
import { ServidorIndisponivel } from "../src/lib/renovar-sessao.ts";
import { tira } from "../../../scripts/lib/varredor.mjs";
import { chamarPublico, linkSemDocumento } from "../src/lib/publico.ts";

// Troca o fetch global por uma resposta fixa e guarda as chamadas feitas (o openapi-fetch lê o fetch global ao criar o cliente).
const fetchOriginal = globalThis.fetch;
function comResposta(res) {
  const chamadas = [];
  globalThis.fetch = async (req) => {
    chamadas.push(req);
    return res.clone();
  };
  return chamadas;
}
test.after(() => {
  globalThis.fetch = fetchOriginal;
});

const json = (corpo, status, tipo = "application/problem+json") =>
  new Response(JSON.stringify(corpo), { status, headers: { "Content-Type": tipo } });

/** Chamada pública como a das telas: um cliente novo (para usar o fetch trocado) passando por `chamarPublico`. */
const chamar = (res, caminho = "/publico/pedidos/{token}", padrao) => {
  const chamadas = comResposta(res);
  const cli = criarClientePublico("http://loja.nitrous.test"); // no node a URL precisa ser absoluta
  const p = caminho.endsWith("/assinar")
    ? cli.POST(caminho, { params: { path: { token: "x" } }, body: { nome: "A", concordo: true, hash: "h" } })
    : cli.GET(caminho, { params: { path: { token: "x" } } });
  return { chamadas, resultado: chamarPublico(p, padrao) };
};
const erroDe = async (r) => {
  try {
    await r.resultado;
  } catch (e) {
    return e;
  }
  assert.fail("devia lançar");
};

test("sucesso: vai para /v1/publico sem cookie nem Authorization, e o método passa", async () => {
  const get = chamar(json({ numero: 7 }, 200, "application/json"), "/publico/notas/{token}/danfe");
  assert.deepEqual(await get.resultado, { numero: 7 });
  assert.equal(new URL(get.chamadas[0].url).pathname, "/v1/publico/notas/x/danfe");
  assert.equal(get.chamadas[0].credentials, "omit");
  assert.equal(get.chamadas[0].headers.get("authorization"), null);

  const post = chamar(json({}, 200, "application/json"), "/publico/pedidos/{token}/assinar");
  await post.resultado;
  assert.equal(post.chamadas[0].method, "POST");
  assert.equal(post.chamadas[0].credentials, "omit");
});

test("link expirado (410): usa o detail da API e, sem detail, o texto de link expirado", async () => {
  const com = await erroDe(chamar(json({ title: "Gone", status: 410, detail: "Link vencido em 01/12." }, 410)));
  assert.ok(com instanceof ApiError);
  assert.equal(com.status, 410);
  assert.equal(com.message, "Link vencido em 01/12.");

  const sem = await erroDe(chamar(json({ title: "Gone", status: 410 }, 410)));
  assert.equal(sem.message, "Este link expirou. Solicite um novo link a quem enviou.");
});

test("limite de tentativas (429): sem detail mostra o aviso de espera; com detail, o detail", async () => {
  // Formato do limite.go: sem detail.
  const generico = await erroDe(chamar(json({ title: "Too Many Requests", status: 429 }, 429)));
  assert.equal(generico.status, 429);
  assert.equal(generico.message, "Muitas tentativas seguidas. Aguarde um momento e tente novamente.");

  const comDetail = await erroDe(chamar(json({ title: "Too Many Requests", status: 429, detail: "Você já enviou várias vezes hoje." }, 429), "/publico/pedidos/{token}/assinar"));
  assert.equal(comDetail.message, "Você já enviou várias vezes hoje.");
});

test("erro sem corpo JSON cai no texto padrão da tela; 404 sem detail usa o texto de link não encontrado", async () => {
  const html = await erroDe(chamar(new Response("<html>502</html>", { status: 502, headers: { "Content-Type": "text/html" } }), "/publico/pedidos/{token}", "Não foi possível assinar."));
  assert.equal(html.message, "Não foi possível assinar.");

  const nao = await erroDe(chamar(json({ title: "Not Found", status: 404 }, 404), "/publico/notas/{token}/danfe"));
  assert.equal(nao.message, "Link não encontrado. Ele pode estar incompleto. Contate quem enviou.");
});

// ROB-91: o cliente do link (hotel, aeroporto) recebe «tente de novo», não o «Unexpected token '<'» do openapi-fetch.
test("200 com HTML (portal de rede) vira ServidorIndisponivel com o texto do 503 público; o 404 segue «Link não encontrado»", async () => {
  const portal = () => new Response("<html><body>Entrar na rede</body></html>", { status: 200, headers: { "Content-Type": "text/html" } });
  const e = await erroDe(chamar(portal()));
  assert.ok(e instanceof ServidorIndisponivel);
  assert.equal(e.message, "Não foi possível carregar. Tente novamente.");
  const comPadrao = await erroDe(chamar(portal(), "/publico/pedidos/{token}", "Não foi possível assinar."));
  assert.ok(comPadrao instanceof ServidorIndisponivel);
  assert.equal(comPadrao.message, "Não foi possível assinar.");
  // a promessa que já rejeita com o SyntaxError do openapi-fetch (corpo cortado) tem o mesmo destino
  await assert.rejects(chamarPublico(Promise.reject(new SyntaxError("Unexpected end of JSON input"))), (x) => x instanceof ServidorIndisponivel);
  const outro = new TypeError("Failed to fetch");
  await assert.rejects(chamarPublico(Promise.reject(outro)), (x) => x === outro);
  const nao = await erroDe(chamar(json({ title: "Not Found", status: 404 }, 404), "/publico/notas/{token}/danfe"));
  assert.ok(nao instanceof ApiError);
  assert.equal(nao.message, "Link não encontrado. Ele pode estar incompleto. Contate quem enviou.");
});

// QUAL-47: a cotação do fornecedor passa por `chamarPublico` e decide pelo status: 4xx (menos 429) = link que não serve; o resto (500, resposta que não é da API) = «tente de novo».
test("cotação pública: 404 e 401 vêm como ApiError 4xx (link que não existe); 500 e HTML no 200 não são 4xx", async () => {
  const rota = "/publico/cotacoes/{token}";
  for (const status of [404, 401, 410]) {
    const e = await erroDe(chamar(json({ title: "x", status }, status), rota));
    assert.ok(e instanceof ApiError);
    assert.equal(e.status, status);
  }
  assert.equal((await erroDe(chamar(json({ title: "Erro", status: 500 }, 500), rota))).status, 500);
  const html = await erroDe(chamar(new Response("<html>Entrar na rede</html>", { status: 200, headers: { "Content-Type": "text/html" } }), rota));
  assert.ok(html instanceof ServidorIndisponivel);
  assert.ok(!(html instanceof ApiError));
  const nao = await erroDe(chamar(json({ title: "Not Found", status: 404 }, 404), rota));
  assert.equal(nao.message, "Link não encontrado. Ele pode estar incompleto. Contate quem enviou.");
});

test("DUP-89: só 401/403 (link sem acesso), 404, 410 e o token cortado (422; o 400 só por defesa) são «link sem documento»; 500, 429 e a queda de rede pedem «Tentar de novo»", async () => {
  for (const [status, esperado] of [[401, true], [403, true], [404, true], [410, true], [400, true], [422, true], [500, false], [429, false], [502, false]]) {
    const e = await erroDe(chamar(json({ status }, status)));
    assert.equal(linkSemDocumento(e), esperado, `status ${status}`);
  }
  assert.equal(linkSemDocumento(new TypeError("Failed to fetch")), false);
  assert.equal(linkSemDocumento(undefined), false);
});

// ROB-11/ROB-12: fora de lib/publico.ts, nenhum arquivo cita um caminho público (`/v1/publico…` ou `"/publico/…"` do api.client) sem estar na lista.
// Fetch cru manda o cookie e perde os textos de 410/429; use `chamarPublico(clientePublico.…)`. Comentários não contam (`tira`).
const PERMITIDOS = {
  "lib/observabilidade/iniciar.ts": "já usa credentials: omit",
  "pages/fiscal/Danfe.tsx": "href de download (navegação por <a>)",
  "pages/PortalCliente.tsx": "href de download (<a>)",
  "pages/estoque/PedidoCompraPublico.tsx": "href do PDF do pedido (navegação por <a>, sem sessão)",
  "pages/itens/CatalogoPublico.tsx": "href do PDF e src das fotos do catálogo (navegação por <a> e <img>, sem sessão); a lista vai por chamarPublico (CAT-01)",
};
// `clientePublico.GET("/publico/…")` é o caminho certo; `api.client.…("/publico/…")` (cliente logado: cookie e renovação de sessão) reprova em qualquer arquivo.
const CLIENTE_PUBLICO = /clientePublico\s*\.\s*(GET|POST|PUT|PATCH|DELETE)\(\s*["'`]\/publico\//g;
const CLIENTE_LOGADO = /\bapi\s*\.\s*client\s*\.\s*(GET|POST|PUT|PATCH|DELETE)\(\s*["'`]\/publico\//;
export function achadosPublicos(arquivos) {
  return Object.keys(arquivos).filter((f) => {
    if (f.endsWith("lib/publico.ts")) return false;
    const codigo = tira(arquivos[f]);
    if (CLIENTE_LOGADO.test(codigo)) return true;
    return !(f in PERMITIDOS) && /\/v1\/publico|["'`]\/publico\//.test(codigo.replace(CLIENTE_PUBLICO, ""));
  });
}

test("só lib/publico.ts (e a lista com motivo) fala com caminhos públicos", async () => {
  const { readdirSync, readFileSync } = await import("node:fs");
  const { join, relative } = await import("node:path");
  const raiz = new URL("../src", import.meta.url).pathname;
  const arquivos = {};
  const varrer = (dir) => {
    for (const e of readdirSync(dir, { withFileTypes: true })) {
      const caminho = join(dir, e.name);
      if (e.isDirectory()) varrer(caminho);
      else if (/\.(ts|tsx)$/.test(e.name)) arquivos[relative(raiz, caminho)] = readFileSync(caminho, "utf8");
    }
  };
  varrer(raiz);
  assert.deepEqual(achadosPublicos(arquivos), []);
  for (const f of Object.keys(PERMITIDOS)) assert.ok(f in arquivos, `${f} saiu da lista de permitidos? remova a entrada`);
});

test("a guarda pega um fetch cru plantado e ignora comentário", () => {
  assert.deepEqual(achadosPublicos({ "pages/X.tsx": "fetch(`/v1/publico/x`)" }), ["pages/X.tsx"]);
  assert.deepEqual(achadosPublicos({ "pages/X.tsx": 'api.client.GET("/publico/x")' }), ["pages/X.tsx"]);
  assert.deepEqual(achadosPublicos({ "pages/PortalCliente.tsx": 'api.call(api.client.GET("/publico/x"))' }), ["pages/PortalCliente.tsx"], "api.client vale mesmo em arquivo permitido");
  assert.deepEqual(achadosPublicos({ "pages/X.tsx": 'chamarPublico(clientePublico.GET("/publico/x"))' }), []);
  assert.deepEqual(achadosPublicos({ "pages/X.tsx": "// fetch(`/v1/publico/x`)\n/* \"/publico/y\" */" }), []);
});
