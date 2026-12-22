import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { apiLogada, entrar, SENHA } from "./helpers/empresa";
import { verificarTelaResponsiva } from "./helpers/layout";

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
    { chave: "vendas.desconto_mensal_valor", papel_regra: "valor", livre_ate: "100", teto: "200" },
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
  const saldo = async () => (await vendedor.get("/campo/regras")).limites.find((l: { chave: string }) => l.chave === "vendas.desconto_mensal_valor").texto;
  const antes = ativo ? await saldo() : "";
  await converter();
  await expect(page).toHaveURL("/vendas/" + pedido.id);
  if (ativo) {
    expect(antes).toContain("Saldo em");
    expect(await saldo()).not.toBe(antes);
    const cancelada = (await dono.get("/situacoes-pedido")).find((s: { etapa: string; nome: string }) => s.etapa === "venda" && s.nome === "Cancelada");
    await dono.put(`/vendas/${pedido.id}/situacao`, { situacao_id: cancelada.id });
    expect(await saldo()).toBe(antes);
    sqlNoBanco(`DO $$ BEGIN IF (SELECT count(*) FROM audit_log WHERE entidade_id='${pedido.id}' AND acao='limite_consumo') <> 2 THEN RAISE EXCEPTION 'Faltou consumo ou estorno'; END IF; END $$`, process.env.E2E_DB_LIMITES);
  }
});

// PERM-32: conferência visual de Limites, Alçada (fluxo + substitutos/delegações), Aprovações de agentes e AprovacaoCaixa nos 7 tamanhos e 2 temas.
test("PERM-32: conferência visual de Limites, Alçada, Aprovações de agentes e caixa de aprovação", async ({ page, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "perm32-lim", empresa: "PERM32 Limites", nome: "Dona Limites" }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  const grupo = await dono.post("/grupos-acesso", {
    nome: "Vendedor aprovação",
    permissoes: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.vendas.criar", "vendas.vendas.ver", "itens.produtos.ver", "alcada.ver", "alcada.solicitar"],
  });
  const emailVend = "v." + dono.email;
  await dono.post("/funcionarios", { nome: "Vendedora Aprov", email: emailVend, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const pessoa = ((await dono.get("/acesso/pessoas")) as { id: string; email: string }[]).find((p) => p.email === emailVend)!;
  const cliente = await dono.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Aprov Visual" });
  const item = await dono.post("/produtos", { nome: "Produto Aprov", custo: "10", lojas: [{ loja_id: loja, atual: "5" }] });
  await dono.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "venda", limite: "100", ativo: true });
  const vendedor = await apiLogada(request, emailVend);
  const pedido = await vendedor.post("/orcamentos", { cliente_id: cliente.id, data: "2026-11-08", condicao: "avista", itens: [{ item_id: item.id, quantidade: "1", valor_unit: "500,00" }] });
  await vendedor.post("/aprovacoes", { tipo: "venda", alvo_id: pedido.id, motivo: "Conferência visual PERM-32" });

  await entrar(page, dono.email, { exato: true, titulo: "Dona" });

  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Limites" }).click();
  await expect(page.getByTestId("lim-editor")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-limites-empresa");

  await page.getByTestId("lim-tipo-usuario").click();
  await page.getByTestId("lim-sujeito").selectOption(pessoa.id);
  await expect(page.getByTestId("lim-efetivo")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-limites-pessoa");

  await page.goto("/configuracoes/alcada");
  await expect(page.getByTestId("alcada-regra")).toBeVisible();
  await page.getByTestId("alcada-fluxo-abrir").click();
  await expect(page.getByTestId("alcada-fluxo-editor")).toBeVisible();
  await expect(page.getByTestId("alcada-substitutos")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-alcada-fluxo-substitutos");

  await page.goto("/configuracoes/aprovacoes-mcp");
  await expect(page.getByRole("heading", { name: /Aprovações/ }).first()).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-aprovacoes-mcp");

  await page.goto(`/orcamentos/${pedido.id}`);
  await expect(page.getByTestId("aprovacao-caixa")).toBeVisible();
  await expect(page.getByTestId("aprovar")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-aprovacao-caixa");
});
