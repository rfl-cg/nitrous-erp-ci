import { empresaPorApi } from "./helpers/api-empresa";
import { test, expect } from "@playwright/test";
import { createHash } from "node:crypto";
import { apiUrl } from "./api-url";

for (const permitir of [true, false]) {
  test(`OAuth: ${permitir ? "permitir, usar e revogar" : "recusar"} aplicativo`, async ({
    browser,
  }, info) => {
    const page = await browser.newPage();
    try {
      const senha = "senha-oauth-123";
      const api = await apiUrl(page.request);
      const { email, post } = await empresaPorApi(page.request, { prefixo: `oauth.${permitir}`, empresa: "OAuth E2E", nome: "Operador OAuth", senha, base: api }, info);
      const loja = (await post("/lojas", { nome: "Filial OAuth" })).id;
      let r = await page.request.post(api + "/oauth/register", {
        data: {
          client_name: "Agente E2E",
          redirect_uris: ["http://127.0.0.1:43219/cb"],
        },
      });
      expect(r.status()).toBe(201);
      const client = (await r.json()).client_id;
      const verifier = "a".repeat(43),
        challenge = createHash("sha256").update(verifier).digest("base64url");
      const q = new URLSearchParams({
        client_id: client,
        redirect_uri: "http://127.0.0.1:43219/cb",
        response_type: "code",
        code_challenge: challenge,
        code_challenge_method: "S256",
        resource: api + "/mcp",
        state: "estado + original",
        scope: "mcp:read",
      });
      let callback: URL | undefined;
      await page.route("http://127.0.0.1:43219/cb**", async (route) => {
        callback = new URL(route.request().url());
        await route.fulfill({
          contentType: "text/html",
          body: "Retorno OAuth recebido",
        });
      });
      await page.context().clearCookies();
      await page.goto(api + "/oauth/authorize?" + q);
      await page.getByLabel("E-mail").fill(email);
      await page.getByLabel("Senha").fill(senha);
      await page.getByRole("button", { name: "Entrar", exact: true }).click();
      await expect(
        page.getByRole("heading", { name: "Conectar aplicativo" }),
      ).toBeVisible();
      await expect(page.getByText("Agente E2E", { exact: true })).toBeVisible();
      await expect(page.getByTestId("oauth-destino")).toHaveText(
        "127.0.0.1:43219",
      );
      await page.getByRole("combobox", { name: "Loja" }).selectOption(loja);
      await page
        .getByRole("button", {
          name: permitir ? "Permitir" : "Recusar",
          exact: true,
        })
        .click();
      await expect
        .poll(() => callback?.searchParams.get("state"))
        .toBe("estado + original");
      if (!permitir) {
        expect(callback!.searchParams.get("error")).toBe("access_denied");
        return;
      }
      r = await page.request.post(api + "/oauth/token", {
        form: {
          grant_type: "authorization_code",
          client_id: client,
          redirect_uri: "http://127.0.0.1:43219/cb",
          resource: api + "/mcp",
          code_verifier: verifier,
          code: callback!.searchParams.get("code")!,
        },
      });
      expect(r.ok(), await r.text()).toBeTruthy();
      const token = (await r.json()).access_token;
      const mcpHeaders = {
        Authorization: `Bearer ${token}`,
        Accept: "application/json, text/event-stream",
        "MCP-Protocol-Version": "2025-06-18",
      };
      r = await page.request.post(api + "/mcp", {
        headers: mcpHeaders,
        data: { jsonrpc: "2.0", id: 1, method: "tools/list", params: {} },
      });
      expect(r.ok(), await r.text()).toBeTruthy();
      expect(await r.text()).toContain("buscar_clientes");
      await page.goto("/configuracoes/aplicativos");
      await expect(page.getByRole("cell", { name: "Agente E2E Operador OAuth", exact: true })).toBeVisible();
      await expect(
        page.getByRole("cell", { name: "Filial OAuth", exact: true }),
      ).toBeVisible();
      await page.getByRole("button", { name: "Revogar", exact: true }).click();
      await page
        .getByRole("dialog")
        .getByRole("button", { name: "Revogar", exact: true })
        .click();
      await expect(
        page.getByText("Nenhum aplicativo conectado."),
      ).toBeVisible();
      r = await page.request.post(api + "/mcp", {
        headers: mcpHeaders,
        data: { jsonrpc: "2.0", id: 2, method: "tools/list", params: {} },
      });
      expect(r.status()).toBe(401);
    } finally {
      await page.close();
    }
  });
}
