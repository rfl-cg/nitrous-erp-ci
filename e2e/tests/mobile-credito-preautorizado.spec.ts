import { confirmarNoCelular, provarPergunta } from "./helpers/acesso";
import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { montarPedido } from "./helpers/pedido-passos";
import { contextoDoPerfil } from "./helpers/perfil";

// PERM-16b: quem aprova libera um desconto extra, o vendedor vê no campo, a revogação tira na hora e o de quem deixou de aprovar fica suspenso.
test("o crédito pré-autorizado é liberado, aparece para o vendedor e é revogado", async ({ page, browser, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "credito-pre", empresa: "Campo Credito", nome: "Dona Credito" }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  const tabela = (await dono.get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao);
  await dono.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Credito", documento: "86288366757" });
  await dono.post("/produtos", { nome: "Sal Credito", custo: "3", precos: [{ tabela_id: tabela.id, valor: "5.00" }], lojas: [{ loja_id: loja, atual: "50" }] });
  const grupo = (await dono.get("/grupos-acesso")).find((g: { nome: string }) => g.nome === "Vendedor");
  const email = "v." + dono.email;
  const vera = await dono.post("/funcionarios", { nome: "Vera Credito", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  await dono.put("/acesso/limites", { sujeito_tipo: "grupo", sujeito_id: grupo.id, limites: [
    { chave: "vendas.desconto_item_pct", papel_regra: "valor", livre_ate: "5", teto: "20" },
  ] });
  const ativo = sqlNoBanco(`UPDATE acesso_config SET modo = '{"vendas":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`, process.env.E2E_DB_LIMITES);
  test.skip(!ativo, "sem E2E_DB_LIMITES para ligar o módulo");

  await entrar(page, dono.email, { aguardarSaida: true });
  await page.goto("/configuracoes/credito-preautorizado");
  const tela = page.getByTestId("credito-pre");
  await expect(tela).toContainText("Desativado nesta empresa");
  await tela.getByRole("switch", { name: "Usar o crédito pré-autorizado" }).click();
  await confirmarNoCelular(page, "Ativar crédito");
  await expect(tela).toContainText("Ativado nesta empresa");
  await expect(tela).toContainText("não excede o que você pode aprovar");
  await tela.getByRole("combobox", { name: "Vendedor" }).selectOption({ label: "Vera Credito" });
  await tela.getByRole("textbox", { name: "Valor do crédito" }).fill("30,00");
  await tela.getByRole("textbox", { name: "Motivo" }).fill("Viagem");
  await provarPergunta(page, () => page.getByTestId("credito-conceder").click(), "Liberar crédito", () => dono.get("/creditos-preautorizados"));
  const item = page.getByTestId("credito-item");
  await expect(item).toHaveCount(1);
  await expect(item).toContainText("Vera Credito");
  await expect(item).toContainText("disponível");
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page);
  }

  const ctx = await contextoDoPerfil(browser, info);
  try {
    const vendedora = await ctx.newPage();
    await entrar(vendedora, email, { aguardarSaida: true });
    await montarPedido(vendedora, "Cliente Credito", "Sal Credito");
    const bloco = vendedora.getByTestId("campo-credito");
    await expect(bloco).toContainText("30,00");
    await expect(bloco).toContainText("acima do seu limite");
    for (const tema of TEMAS) {
      await aplicarTema(vendedora, tema);
      await semRolagemLateral(vendedora);
    }

    await item.getByRole("button", { name: "Revogar" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Revogar" }).click();
    await expect(page.getByTestId("credito-vazio")).toBeVisible();
    await tela.getByRole("tab", { name: "Todos" }).click();
    await expect(item).toContainText("revogado");

    await vendedora.reload();
    await expect(vendedora.getByTestId("campo-frase")).toBeVisible();
    await expect(bloco).toHaveCount(0);

    // quem concedeu deixa de aprovar: o crédito fica suspenso, com o motivo, para quem concede e para o vendedor
    const supervisao = { nome: "Supervisao Credito", permissoes: ["alcada.ver", "alcada.aprovar", "vendas.vendas.ver"] };
    const sup = await dono.post("/grupos-acesso", supervisao);
    const emailSup = "s." + dono.email;
    await dono.post("/funcionarios", { nome: "Sara Credito", email: emailSup, lojas: [loja], acesso: { permitir: true, grupo_id: sup.id, senha: SENHA } });
    const sessao = await request.post("/v1/auth/login?modo=token", { data: { email: emailSup, senha: SENHA } });
    expect(sessao.ok(), await sessao.text()).toBeTruthy();
    const concedido = await request.post("/v1/creditos-preautorizados", {
      headers: { Authorization: `Bearer ${(await sessao.json()).access_token}` },
      data: { funcionario_id: vera.id, valor: "10" },
    });
    expect(concedido.status(), await concedido.text()).toBe(201);
    await dono.put(`/grupos-acesso/${sup.id}`, { ...supervisao, permissoes: ["alcada.ver", "vendas.vendas.ver"] });

    const motivo = "Crédito suspenso: quem concedeu já não aprova descontos.";
    await page.reload();
    const suspenso = item.filter({ hasText: "Sara Credito" });
    await expect(suspenso).toContainText("suspenso ·");
    await expect(suspenso).toContainText(motivo);
    await vendedora.reload();
    await expect(bloco).toContainText(motivo);
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page);
      await aplicarTema(vendedora, tema);
      await semRolagemLateral(vendedora);
    }
  } finally {
    await ctx.close();
  }
});
