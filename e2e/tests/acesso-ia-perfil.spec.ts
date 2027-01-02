import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { cadastrarEmpresa, emailUnico, entrar } from "./helpers/empresa";
import { verificarTelaResponsiva } from "./helpers/layout";

test("Perfil de IA e uso sem chamadas ao modelo", async ({ page }, info) => {
  await cadastrarEmpresa(page, "Perfil de IA", emailUnico("perfil.ia", info), { nome: "Admin IA" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "IA", exact: true }).click();
  const painel = page.getByRole("region", { name: "Perfil de IA" });
  await expect(painel.getByText("Uso de IA", { exact: true })).toBeVisible();
  await expect(painel.getByText(/Total do mês/)).toBeVisible();
  await expect(painel.getByText(/Salvar um rascunho/)).toBeVisible();
  // PERM-39/40: «Meu uso de IA» mostra o gasto, as propostas e a retenção efetiva do histórico (90 dias sem perfil)
  await expect(painel.getByTestId("meu-uso-ia")).toContainText("Conversas no mês");
  await expect(painel.getByTestId("retencao-ia")).toContainText("armazenadas por 90 dias");
  // empresa nova: o motor está em modo compatível e a tela diz que publicar ainda não barra nada
  await expect(painel.getByTestId("ia-modo")).toContainText("ainda não está ativada");
  expect(await painel.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
});

test("Perfil de IA: salvar, publicar e o servidor barra o que ficou fora", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "perfil.pub", empresa: "Perfil IA publica", nome: "Dona IA" }, info);
  await entrar(page, api.email, { exato: true, titulo: "Dona" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "IA", exact: true }).click();
  const painel = page.getByRole("region", { name: "Perfil de IA" });
  await expect(painel.getByText("Nenhum perfil publicado")).toBeVisible();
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
  if (!real) {
    // na CI o banco da pilha vem em E2E_DB (scripts/ci-local.sh): sem ele este teste não provaria o servidor, então falha em vez de passar em branco
    expect(process.env.CI, "E2E_DB precisa estar definido na CI").toBeFalsy();
    return; // fora da CI: o lado do servidor é o do TestAcessoPERM36Publicacao, em Go
  }
  await page.reload();
  await page.getByRole("tab", { name: "IA", exact: true }).click();
  await expect(painel.getByTestId("ia-modo")).toContainText("está ativa");  const res = await request.post("/mcp", {
    headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
    data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "criar_cliente", arguments: { tipo_pessoa: "PF", nome: "Bloqueado pelo perfil" } } },
  });
  const texto = await res.text();
  expect(texto).toContain("ferramenta_fora_do_perfil");
  expect(texto).not.toContain("aguardando_aprovacao");

  // controle positivo: o que o perfil libera (Vendas, com os canais em «Herdar») roda; sem ele um perfil que bloqueia tudo passaria no teste
  const liberada = await request.post("/mcp", {
    headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
    data: { jsonrpc: "2.0", id: 2, method: "tools/call", params: { name: "consultar_metas", arguments: {} } },
  });
  const textoLiberada = await liberada.text();
  expect(textoLiberada).not.toContain("ferramenta_fora_do_perfil");
  expect(textoLiberada).not.toContain('"isError":true');
});

// PERM-32 + PERM-42: conferência visual da aba IA nos 7 tamanhos, 2 temas, teclado e alvos de 44 px.
test("PERM-32: conferência visual da aba IA (empresa, grupo e uso)", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "perm32-ia", empresa: "PERM32 IA", nome: "Gestora IA" }, info);
  const grupo = (await api.post("/grupos-acesso", { nome: "Vendedor IA", permissoes: ["vendas.orcamentos.ver"] })) as { id: string };
  await entrar(page, api.email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "IA", exact: true }).click();
  const painel = page.getByRole("region", { name: "Perfil de IA" });
  await expect(painel.getByTestId("ia-modo")).toBeVisible();
  await expect(painel.getByTestId("meu-uso-ia")).toBeVisible();
  await expect(painel.getByText(/Total do mês/)).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-ia-empresa");

  await painel.getByRole("checkbox", { name: "Herdar módulos e propostas" }).uncheck();
  await expect(painel.getByRole("heading", { name: "Módulos liberados" })).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-ia-herda-desligado");

  await painel.getByLabel("Perfil de").selectOption("grupo");
  await painel.getByLabel(/^Grupo/).selectOption(grupo.id);
  await expect(painel.getByText(/Teto de IA do grupo por dia/)).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-ia-grupo");
});
