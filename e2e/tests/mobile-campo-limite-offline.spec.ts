import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { adicionarAoPedido, cartaoRascunho, clienteDoCache, guardado, pagarERevisar } from "./helpers/pedido-passos";
import { contextoDoPerfil } from "./helpers/perfil";

test("o pedido sem sinal acima do limite vira um orçamento aguardando aprovação", async ({ browser, request }, info) => {
  test.skip(!process.env.E2E_PWA_URL, "sem E2E_PWA_URL para o serviço offline");
  const dono = await empresaPorApi(request, { prefixo: "fila-limite", empresa: "Campo Limite", nome: "Dona Campo" }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  const tabela = (await dono.get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao);
  const cliente = await dono.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Campo", documento: "86288366757" });
  await dono.post("/produtos", { nome: "Sal Campo", custo: "3", precos: [{ tabela_id: tabela.id, valor: "5.00" }], lojas: [{ loja_id: loja, atual: "50" }] });
  const grupo = (await dono.get("/grupos-acesso")).find((g: { nome: string }) => g.nome === "Vendedor");
  const email = "v." + dono.email;
  await dono.post("/funcionarios", { nome: "Vera Campo", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  await dono.put("/acesso/limites", { sujeito_tipo: "grupo", sujeito_id: grupo.id, limites: [
    { chave: "vendas.valor_max_pedido", papel_regra: "valor", livre_ate: "1", teto: "100" },
  ] });
  const ativo = sqlNoBanco(`UPDATE acesso_config SET modo = '{"vendas":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`, process.env.E2E_DB_LIMITES);
  test.skip(!ativo, "sem E2E_DB_LIMITES para ligar o módulo");
  const ctx = await contextoDoPerfil(browser, info, { baseURL: process.env.E2E_PWA_URL });
  try {
    const page = await ctx.newPage();
    await entrar(page, email, { aguardarSaida: true });
    await page.goto("/campo");
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    for (const nome of ["catalogo", "clientes", "formas_pagamento"]) {
      await expect.poll(async () => (await guardado(page, nome)).length, { timeout: 30_000 }).toBeGreaterThan(0);
    }
    await expect.poll(async () => JSON.stringify(await guardado(page, "meta")), { timeout: 30_000 }).toContain("desconto_max_pct");
    await page.evaluate(async () => { await navigator.serviceWorker.ready; });
    await ctx.setOffline(true);
    await page.reload();
    await expect(page.getByTestId("campo-sem-sinal")).toContainText("Sem conexão");
    await adicionarAoPedido(page, "Sal Campo");
    await clienteDoCache(page, "Cliente Campo");
    await pagarERevisar(page, "Cliente Campo");
    await page.getByTestId("campo-enviar").click();
    await expect(cartaoRascunho(page, "Cliente Campo").getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
    await ctx.setOffline(false);
    await expect(page.getByTestId("campo-sincronia-enviado")).toHaveCount(1, { timeout: 30_000 });
    await page.getByTestId("campo-sincronia-fechar").click(); // o resumo da sincronia cobre a tela e barraria o toque na aba
    const pedidos = (await dono.get("/orcamentos?cliente_id=" + cliente.id)).items;
    expect(pedidos).toHaveLength(1);
    const pendentes = (await dono.get("/aprovacoes?estado=pendente")).items;
    expect(pendentes).toHaveLength(1);
    expect(pendentes[0].alvo_id).toBe(pedidos[0].id);
    await page.goto("/campo/rascunhos");
    await page.getByRole("tab", { name: /No sistema/ }).click();
    const cartao = page.getByTestId("campo-no-sistema");
    await expect(cartao).toContainText("Aguardando aprovação");
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page);
    }
    await dono.post(`/aprovacoes/${pendentes[0].id}/aprovar`, {});
    await page.reload();
    await page.getByRole("tab", { name: /No sistema/ }).click();
    await expect(cartao).toContainText("Cliente Campo");
    await expect(cartao).not.toContainText("Aguardando aprovação");
    expect((await dono.get("/vendas?cliente_id=" + cliente.id)).items).toHaveLength(0);
  } finally {
    await ctx.close();
  }
});
