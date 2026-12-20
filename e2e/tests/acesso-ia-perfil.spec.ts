import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { cadastrarEmpresa, emailUnico, entrar } from "./helpers/empresa";

test("Perfil de IA e uso sem chamadas ao modelo", async ({ page }, info) => {
  await cadastrarEmpresa(page, "Perfil de IA", emailUnico("perfil.ia", info), { nome: "Admin IA" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "IA", exact: true }).click();
  const painel = page.getByRole("region", { name: "Perfil de IA" });
  await expect(painel.getByText("Uso de IA", { exact: true })).toBeVisible();
  await expect(painel.getByText(/Total do mês/)).toBeVisible();
  await expect(painel.getByText(/Salvar um rascunho/)).toBeVisible();
  expect(await painel.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
});

test("Perfil de IA: salvar, publicar e o servidor barra o que ficou fora", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "perfil.pub", empresa: "Perfil IA publica", nome: "Dona IA" }, info);
  await entrar(page, api.email, { exato: true, titulo: "Dona IA" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "IA", exact: true }).click();
  const painel = page.getByRole("region", { name: "Perfil de IA" });
  await expect(painel.getByText("Nada publicado")).toBeVisible();
  await expect(painel.getByRole("button", { name: "Publicar perfil" })).toBeDisabled();

  await painel.getByRole("checkbox", { name: "Herdar módulos e propostas" }).uncheck();
  await painel.getByRole("checkbox", { name: "Vendas", exact: true }).check();
  await painel.getByRole("checkbox", { name: "Bloquear Fiscal", exact: true }).check();
  await painel.getByLabel("Canal Voz").selectOption("negar");
  await painel.getByRole("button", { name: "Salvar rascunho" }).click();
  await expect(page.getByText("Rascunho salvo.")).toBeVisible();
  await expect(painel.getByText("Há um rascunho não publicado.")).toBeVisible();
  await painel.getByRole("button", { name: "Publicar perfil" }).click();
  await expect(page.getByText("Perfil de IA publicado.")).toBeVisible();
  await expect(painel.getByText("Há um perfil publicado.")).toBeVisible();

  await page.reload();
  await page.getByRole("tab", { name: "IA", exact: true }).click();
  await expect(painel.getByRole("checkbox", { name: "Vendas", exact: true })).toBeChecked();
  await expect(painel.getByRole("checkbox", { name: "Bloquear Fiscal", exact: true })).toBeChecked();
  await expect(painel.getByLabel("Canal Voz")).toHaveValue("negar");
  expect(await painel.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);

  // o servidor aplica o perfil publicado: com a IA em modo ativo, o agente (chave de API) não usa a ferramenta de um módulo que ficou de fora
  const chave = (await api.post("/chaves-api", { nome: "Agente perfil IA", escopos: ["mcp:read", "mcp:write"] })).chave as string;
  const real = sqlNoBanco(`UPDATE acesso_config SET modo = '{"ia":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${api.email}')`);
  if (!real) return; // sem banco da pilha o modo não liga; o lado do servidor é o do TestAcessoPERM36Publicacao, em Go
  const res = await request.post("/mcp", {
    headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
    data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "criar_cliente", arguments: { tipo_pessoa: "PF", nome: "Bloqueado pelo perfil" } } },
  });
  const texto = await res.text();
  expect(texto).toContain("ferramenta_fora_do_perfil");
  expect(texto).not.toContain("aguardando_aprovacao");
});
