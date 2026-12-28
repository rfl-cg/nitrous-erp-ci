import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { verificaLayout } from "./helpers/layout";
import { recarregarAte } from "./helpers/esperas";
import { entrar } from "./helpers/empresa";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-05b: Amazon nos canais de venda. Fluxo inteiro contra a Amazon FALSA (api/cmd/amazonfake, subida pela scripts/ci-local.sh; nunca a
// real): card em Canais, conectar pela Seller Central (state de ida e volta, spapi_oauth_code e selling_partner_id), importar SKUs, receber
// pedidos por CONSULTA periódica (sem webhook), pedido sem pagamento que não baixa estoque, cancelamento e as configurações.
// Computador e perfis de toque (a largura e o toque vêm do perfil; nada aqui amarra ao nome dele).

const amazon = process.env.E2E_AMAZON_URL ?? "";

test.skip(!amazon, "sem E2E_AMAZON_URL (Amazon falsa): suba a pilha pela scripts/ci-local.sh");
usaFakesDosCanais(); // um spec de canais por vez: os falsos têm estado único

test("canais de venda: conectar a Amazon, importar SKUs, pedidos por consulta, pedido sem pagamento e cancelamento", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const vendedor = `A${String(Date.now()).slice(-9)}${info.project.name.replace(/[^0-9]/g, "").slice(0, 2)}E`;
  const sku = `AZ-A-${run}`.toUpperCase();
  const pago = `701-${String(Date.now()).slice(-7)}-0000001`;
  const aberto = `701-${String(Date.now()).slice(-7)}-0000002`;

  // ---- preparo por API: empresa com um produto e a Amazon falsa com um SKU ----
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "amazon", empresa: "Amazon E2E", nome: "Dono Amazon", base: api }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const prod = await request.post(api + "/v1/produtos", { headers: h, data: { nome: "Camiseta Amazon", codigo: sku, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  await request.post(`${amazon}/__fake/reset`);
  await request.post(`${amazon}/__fake/vendedor`, { data: { id: vendedor, brasil: true } });
  await request.post(`${amazon}/__fake/anuncios`, { data: [{ ExtID: sku, Titulo: "Camiseta Amazon Tamanho M", SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- Canais: a Amazon aparece como disponível; escolher, autorizar na Seller Central e voltar ----
  await page.goto("/canais");
  await expect(page.getByText("Nenhuma conta conectada")).toBeVisible();
  await page.getByTestId("conectar-conta").click();
  const janela = page.getByRole("dialog", { name: "Conectar uma conta de canal" });
  await janela.getByTestId("conectar-canal-amazon").click();
  await expect(janela.getByTestId("conectar-canal-amazon")).toHaveAttribute("aria-pressed", "true");
  await expect(janela).toContainText("Seller Central da Amazon Brasil");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await janela.getByTestId("conectar-continuar").click();
  await expect(page).toHaveURL(/\/canais(\?|$)/, { timeout: 30_000 });
  await expect(page.getByText("Conta conectada.").first()).toBeVisible();
  const conta = page.getByTestId("conta-canal");
  await expect(conta).toHaveCount(1);
  await expect(conta).toContainText("Amazon");
  await expect(conta).toContainText(vendedor);
  await expect(conta).toHaveAttribute("data-situacao", "conectada");
  await expect(page.getByTestId("canal-amazon-livre")).toHaveCount(0);
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Anúncios: a importação da conexão liga a camiseta pelo SKU ----
  await page.goto("/canais/anuncios");
  const linhaA = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Camiseta Amazon Tamanho M" });
  await recarregarAte(page, () => expect(linhaA).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaA).toHaveCount(1);
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Consulta periódica: dois pedidos (um pago, um sem pagamento); «Sincronizar» faz a consulta agora ----
  const comprador = { Nome: "Maria Souza", Documento: "52998224725", Tipo: "PF", Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } };
  const itens = [{ AnuncioExtID: sku, SKU: sku, Qtd: 1, Preco: "60.00", Titulo: "Camiseta Amazon Tamanho M" }];
  await request.post(`${amazon}/__fake/pedidos`, {
    data: [
      // data-real: o pedido falso é de agora (a consulta do canal olha o que mudou desde a última rodada)
      { ExtID: pago, Status: "pago", CriadoEm: new Date().toISOString(), Total: "60.00", Frete: "0", Comprador: "comprador_e2e", Itens: itens, Cliente: comprador },
      // data-real: o pedido falso é de agora (a consulta do canal olha o que mudou desde a última rodada)
      { ExtID: aberto, Status: "aguardando_pagamento", CriadoEm: new Date().toISOString(), Total: "60.00", Frete: "0", Comprador: "comprador_e2e", Itens: itens, Cliente: comprador },
    ],
  });
  const contas = (await get("/canais/contas")) as { id: string; canal: string }[];
  const contaId = contas.find((c) => c.canal === "amazon")!.id;
  expect((await request.post(`${api}/v1/canais/contas/${contaId}/sincronizar`, { headers: h })).status()).toBe(202);

  await page.goto("/canais/pedidos");
  await expect(page.getByRole("heading", { level: 1, name: "Pedidos dos canais" })).toBeVisible();
  const linhaP = page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: pago });
  const linhaO = page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: aberto });
  await recarregarAte(page, async () => {
    await expect(linhaP).toHaveCount(1, { timeout: 2000 });
    await expect(linhaO).toHaveCount(1, { timeout: 2000 });
  });
  await expect(linhaP).toHaveCount(1);
  await expect(linhaP).toContainText("Pago");
  await expect(linhaO).toHaveCount(1);
  await expect(linhaO).toContainText("Aguardando pagamento");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // (que o pedido sem pagamento não baixa estoque é conferido no teste Go do service: canais_amazon_test.go)

  // ---- Cancelamento na Amazon: a próxima consulta traz o pedido alterado e a lista mostra cancelado ----
  await request.post(`${amazon}/__fake/status`, { data: { pedido: pago, status: "cancelado" } });
  expect((await request.post(`${api}/v1/canais/contas/${contaId}/sincronizar`, { headers: h })).status()).toBe(202);
  await recarregarAte(page, () => expect(linhaP).toContainText("Cancelado", { timeout: 2000 }));
  await expect(linhaP).toContainText("Cancelado");
  await linhaP.first().click();
  const detalhe = page.getByTestId("pedido-canal-detalhe");
  await expect(detalhe).toContainText(`Pedido ${pago}`);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await detalhe.getByRole("button", { name: "Fechar" }).first().click();
  await expect(page.locator("aside.drawer.open")).toHaveCount(0);

  // ---- Configurações: a conta da Amazon mostra as dicas do canal ----
  await page.goto("/canais/configuracoes");
  await expect(page.getByRole("heading", { level: 1, name: "Configurações" })).toBeVisible();
  await expect(page.getByTestId("cfg-fiscal")).toContainText("A Amazon recebe o XML da nota");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Central de integrações: o cartão da Amazon leva a Canais de venda ----
  await page.goto("/configuracoes/integracoes");
  await expect(page.getByText("Amazon").first()).toBeVisible();
  if (hasTouch) await verificaLayout(page, { formularios: true });
});
