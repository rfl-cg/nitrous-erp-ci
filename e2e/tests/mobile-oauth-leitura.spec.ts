import { createHash } from "node:crypto";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { apiUrl } from "./api-url";
import { empresaPorApi } from "./helpers/api-empresa";
import { conferirAlturaDeToque, conferirNosTemas, semEstouroEmTodas } from "./helpers/layout";
import { perfil } from "./helpers/perfil";

// MCP-G1: na tela «Permitir» a pessoa escolhe «Só consultar» quando o aplicativo pede para alterar. Roda no computador e nos perfis de toque.

const SENHA = "senha-oauth-123";
const RETORNO = "http://127.0.0.1:43219/cb";
const VERIFICADOR = "a".repeat(43);

async function pedir(page: Page, info: TestInfo, scope: string) {
  const api = await apiUrl(page.request);
  const { email } = await empresaPorApi(page.request, { prefixo: "oauth.leitura", empresa: "OAuth Leitura E2E", nome: "Operador Leitura", senha: SENHA, base: api }, info);
  const r = await page.request.post(api + "/oauth/register", { data: { client_name: "Agente Leitor", redirect_uris: [RETORNO] } });
  expect(r.status()).toBe(201);
  const client = (await r.json()).client_id as string;
  const q = new URLSearchParams({ client_id: client, redirect_uri: RETORNO, response_type: "code", code_challenge: createHash("sha256").update(VERIFICADOR).digest("base64url"), code_challenge_method: "S256", resource: api + "/mcp", state: "estado-leitura", scope });
  const retorno: { url?: URL } = {};
  await page.route(RETORNO + "**", async (route) => {
    retorno.url = new URL(route.request().url());
    await route.fulfill({ contentType: "text/html", body: "Retorno OAuth recebido" });
  });
  await page.context().clearCookies();
  await page.goto(api + "/oauth/authorize?" + q);
  await page.getByLabel("E-mail").fill(email);
  await page.getByLabel("Senha").fill(SENHA);
  await page.getByRole("button", { name: "Entrar", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Conectar aplicativo" })).toBeVisible();
  await expect(page.getByRole("combobox", { name: "Loja" })).toBeVisible();
  return { api, client, retorno, q };
}

test("OAuth: «Só consultar» concede só a leitura", async ({ page }, info) => {
  const { api, client, retorno } = await pedir(page, info, "mcp:read mcp:write");
  const grupo = page.getByRole("radiogroup", { name: "O que o aplicativo pode fazer" });
  const alterar = grupo.getByRole("radio", { name: /Consultar e alterar/ });
  const consultar = grupo.getByRole("radio", { name: /Só consultar/ });
  // o padrão é o que o aplicativo pediu
  await expect(alterar).toBeChecked();
  await expect(page.getByText("poderá ler e alterar os dados")).toBeVisible();
  await consultar.click();
  await expect(consultar).toBeChecked();
  await expect(alterar).not.toBeChecked();
  await expect(page.getByText("poderá ler os dados")).toBeVisible();
  if (perfil(info).toque) for (const opcao of [alterar, consultar]) conferirAlturaDeToque((await opcao.boundingBox())!.height, "opção de acesso");
  await semEstouroEmTodas(page, { larguras: perfil(info).larguras });
  await conferirNosTemas(page, info, "oauth-so-consultar");

  await page.getByRole("button", { name: "Permitir", exact: true }).click();
  await expect.poll(() => retorno.url?.searchParams.get("code")).toBeTruthy();
  let r = await page.request.post(api + "/oauth/token", { form: { grant_type: "authorization_code", client_id: client, redirect_uri: RETORNO, resource: api + "/mcp", code_verifier: VERIFICADOR, code: retorno.url!.searchParams.get("code")! } });
  expect(r.ok(), await r.text()).toBeTruthy();
  const token = await r.json();
  expect(token.scope).toBe("mcp:read");

  r = await page.request.post(api + "/mcp", {
    headers: { Authorization: `Bearer ${token.access_token}`, Accept: "application/json, text/event-stream", "MCP-Protocol-Version": "2025-06-18" },
    data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "criar_cliente", arguments: { tipo_pessoa: "PF", nome: "Pelo agente" } } },
  });
  expect(r.ok(), await r.text()).toBeTruthy();
  expect(await r.text()).toContain("só tem o escopo mcp:read");

  await page.goto("/configuracoes/aplicativos");
  await expect(page.getByText("Só consultar", { exact: true }).filter({ visible: true })).toBeVisible();
  await expect(page.getByText("mcp:read", { exact: true }).filter({ visible: true })).toBeVisible();
  await semEstouroEmTodas(page, { larguras: perfil(info).larguras });
});

test("OAuth: pedido só de leitura não mostra a escolha", async ({ page }, info) => {
  await pedir(page, info, "mcp:read");
  await expect(page.getByText("poderá ler os dados")).toBeVisible();
  await expect(page.getByRole("radiogroup")).toHaveCount(0);
});

test("OAuth: a tela mostra o que o servidor leu do pedido", async ({ page }, info) => {
  const { api, q } = await pedir(page, info, "  mcp:read   mcp:write ");
  await expect(page.getByRole("radiogroup", { name: "O que o aplicativo pode fazer" })).toBeVisible();
  // fora da gramática do `scope` (tab, U+0085): nem o servidor redireciona, nem a tela aberta direto oferece «Permitir»
  for (const scope of ["mcp:read\tmcp:write", "mcp:read\u0085mcp:write"]) {
    q.set("scope", scope);
    expect((await page.request.get(api + "/oauth/authorize?" + q, { maxRedirects: 0 })).status()).toBe(400);
    await page.goto("/oauth/autorizar?" + q);
    await expect(page.getByRole("alert")).toContainText("Solicitação inválida");
    await expect(page.getByRole("button", { name: "Permitir", exact: true })).toHaveCount(0);
  }
  // só alteração: sem escolha, e a tela não diz que o aplicativo vai ler
  q.set("scope", "mcp:write");
  await page.goto("/oauth/autorizar?" + q);
  await expect(page.getByText("poderá alterar os dados")).toBeVisible();
  await expect(page.getByRole("radiogroup")).toHaveCount(0);
});
