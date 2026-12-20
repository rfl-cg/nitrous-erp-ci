import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { apiLogada, entrar, SENHA } from "./helpers/empresa";

test("vendedor envia orçamento acima do limite e converte depois da aprovação", async ({ page, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "limites", empresa: "Limites E2E", nome: "Dona Limites" }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  const grupo = await dono.post("/grupos-acesso", { nome: "Venda com limite", permissoes: [
    "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.vendas.criar", "vendas.vendas.ver", "itens.produtos.ver",
  ] });
  const email = "v." + dono.email;
  await dono.post("/funcionarios", { nome: "Vera Limites", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const cliente = await dono.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Limites" });
  const item = await dono.post("/produtos", { nome: "Arroz", custo: "10", lojas: [{ loja_id: loja, atual: "8" }] });
  await dono.put("/acesso/limites", { sujeito_tipo: "grupo", sujeito_id: grupo.id, limites: [
    { chave: "vendas.desconto_item_pct", papel_regra: "valor", livre_ate: "5", teto: "20" },
  ] });
  const ativo = sqlNoBanco(`UPDATE acesso_config SET modo = '{"vendas":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`, process.env.E2E_DB_LIMITES);
  const vendedor = await apiLogada(request, email);
  const pedido = await vendedor.post("/orcamentos", { cliente_id: cliente.id, data: "2026-11-08", condicao: "avista",
    itens: [{ item_id: item.id, quantidade: "2", desconto: "10", desconto_tipo: "percentual" }] });
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/orcamentos/" + pedido.id);
  const converter = async () => {
    await page.getByTestId("acoes-pedido").click();
    await page.getByTestId("gerar-venda").click();
  };
  if (ativo) {
    expect(pedido.aviso_aprovacao).toContain("precisar de aprovação");
    await converter();
    await expect(page.getByTestId("texto-codigo-gerente")).toContainText("Item 1");
    const ap = await vendedor.post("/aprovacoes", { tipo: "venda", alvo_id: pedido.id, motivo: "Desconto comercial" });
    await dono.post(`/aprovacoes/${ap.id}/aprovar`, {});
    await page.reload();
  } else {
    expect(pedido.aviso_aprovacao).toBeFalsy();
  }
  await converter();
  await expect(page).toHaveURL("/vendas/" + pedido.id);
});
