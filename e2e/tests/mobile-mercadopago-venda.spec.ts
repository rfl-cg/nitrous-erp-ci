import { fecharFolha } from "./helpers/esperas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { emailUnico, entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirAcoes, itemDoMenu } from "./helpers/pedido-celular";

// MP-02b: «Gerar link de pagamento» no detalhe da venda (Mercado Pago falso em /v1/teste/mp; nenhuma chamada real). Venda com duas
// parcelas: cada parcela tem o seu bloco; gerar, repetir (mesmo link), copiar e cancelar. Sem conexão, aparece «Conectar».
// O nome mobile-*.spec.ts liga os perfis de toque; as asserções usam isMobile e a largura, não o nome do perfil.

test("Venda: gerar o link de pagamento do Mercado Pago por parcela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const api = await empresaPorApi(request, { prefixo: "mpv", empresa: "Mercado Pago Venda E2E", nome: "Operador Venda MP", cnpj: "11222333000181", base }, info);

  const lojaId = (await api.get("/lojas"))[0].id as string;
  const cliente = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: emailUnico("serra", info) });
  const arroz = (await api.post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojaId, atual: "50" }] })).id as string;
  const sits = (await api.get("/situacoes-pedido")) as { id: string; nome: string; etapa: string }[];
  const concretizada = sits.find((x) => x.nome === "Concretizada" && x.etapa !== "orcamento")!.id;
  const formas = (await api.get("/financeiro/formas-pagamento")) as { id: string; tipo: string }[];
  // data-real: a venda de hoje tem a primeira parcela vencendo hoje; nada aqui confere data
  const hoje = hojeBR();
  const venda = await api.post("/vendas", { cliente_id: cliente.id, data: hoje, situacao_id: concretizada, condicao: "parcelado", itens: [{ item_id: arroz, quantidade: "2", valor_unit: "100,00" }],
    parcelas: [{ vencimento: hoje, valor: "120,00", forma_id: formas[0].id }, { vencimento: "2030-01-10", valor: "80,00", forma_id: formas[0].id }] });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) sem conexão: a venda oferece «Conectar» (Central de integrações)
  await page.goto(`/vendas/${venda.id}`);
  await abrirAcoes(page, info);
  await itemDoMenu(page, info, "gerar-link-pagamento-venda", "Gerar link de pagamento").click();
  await expect(page.getByTestId("mp-venda-parcela")).toHaveCount(2);
  await expect(page.getByTestId("mp-link-conectar").first()).toContainText("não está conectado");
  const conectar = page.getByTestId("mp-link-conectar").first().getByRole("link", { name: /^Conectar/ });
  await expect(conectar).toBeVisible();
  await expect(conectar).toHaveAttribute("href", /\/configuracoes\/integracoes\?.*app=mp/); // leva à Central, no Mercado Pago (o que o link antigo já conferia)
  if (toque) await semRolagemLateral(page);
  await fecharFolha(page, () => page.keyboard.press("Escape"));

  // 2) conectar pela autorização (Mercado Pago falso)
  await page.goto("/configuracoes/integracoes?app=mp");
  const gaveta = page.getByRole("dialog", { name: /Integração Mercado Pago/ }).or(page.getByRole("complementary", { name: /Integração Mercado Pago/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await gaveta.getByTestId("int-token-avancado").waitFor();
  await gaveta.getByTestId("int-conectar").click();
  await expect(page.getByText("Conta conectada.")).toBeVisible();

  // 3) gerar o link da primeira parcela; repetir mostra o mesmo; copiar; cancelar
  await page.goto(`/vendas/${venda.id}`);
  await abrirAcoes(page, info);
  await itemDoMenu(page, info, "gerar-link-pagamento-venda", "Gerar link de pagamento").click();
  const primeira = page.getByTestId("mp-venda-parcela").first();
  await primeira.getByTestId("mp-link-gerar").click();
  const url = primeira.getByTestId("mp-link-url");
  await expect(url).toHaveValue(/\/checkout\//);
  await expect(primeira.getByTestId("mp-link-situacao")).toContainText("Aguardando pagamento");
  const link = await url.inputValue();
  await primeira.getByRole("button", { name: /Copiar link/ }).click();
  await expect(page.getByText("Link copiado.")).toBeVisible();
  // fechar e abrir de novo: o mesmo link ativo, sem botão de gerar outro
  await page.keyboard.press("Escape");
  await abrirAcoes(page, info);
  await itemDoMenu(page, info, "gerar-link-pagamento-venda", "Gerar link de pagamento").click();
  await expect(page.getByTestId("mp-venda-parcela").first().getByTestId("mp-link-url")).toHaveValue(link);
  await expect(page.getByTestId("mp-venda-parcela").first().getByTestId("mp-link-gerar")).toHaveCount(0);
  // a segunda parcela é independente
  await expect(page.getByTestId("mp-venda-parcela").nth(1).getByTestId("mp-link-gerar")).toBeVisible();
  if (toque) await semRolagemLateral(page);
  await page.getByTestId("mp-venda-parcela").first().getByTestId("mp-link-cancelar").click();
  await expect(page.getByTestId("mp-venda-parcela").first().getByTestId("mp-link-situacao")).toContainText("Cancelada");
});
