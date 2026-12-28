import { createHmac } from "node:crypto";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { verificaLayout } from "./helpers/layout";
import { recarregarAte } from "./helpers/esperas";
import { entrar } from "./helpers/empresa";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CV-07: Shopee nos canais de venda. Fluxo inteiro contra a Shopee FALSA (api/cmd/shopeefake, subida pela scripts/ci-local.sh; nunca a
// real): conectar a loja pela autorização (state no redirect, retorno com code e shop_id), importar anúncios, receber pedido por push
// assinado (e recusar o push sem assinatura), ver os status próprios da Shopee e o mapa de status. Computador e perfis de toque.

const shopee = process.env.E2E_SHOPEE_URL ?? "";

// Os mesmos valores com que a scripts/ci-local.sh sobe a API e a Shopee falsa.
const CHAVE_PUSH = "chave-do-push-shopee-falsa";
const URL_PUSH = "https://api.nitrous.test/v1/canais/avisos/shopee";

test.skip(!shopee, "sem E2E_SHOPEE_URL (Shopee falsa): suba a pilha pela scripts/ci-local.sh");
usaFakesDosCanais(); // um spec de canais por vez: os falsos têm estado único

function push(loja: string, pedido: string, status: string) {
  const hora = Math.floor(Date.now() / 1000);
  const corpo = JSON.stringify({ code: 3, shop_id: Number(loja), success: 1, timestamp: hora, data: { ordersn: pedido, status, update_time: hora, completed_scenario: "" } });
  return { corpo, assinatura: createHmac("sha256", CHAVE_PUSH).update(`${URL_PUSH}|${corpo}`).digest("hex") };
}

test("canais de venda: conectar a Shopee, importar anúncios, pedido por push assinado e status próprios", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const loja = `8${String(Date.now()).slice(-8)}`;
  const sku = `SH-A-${run}`.toUpperCase();
  const sn = `SN${String(Date.now()).slice(-9)}${info.project.name.replace(/[^0-9]/g, "").slice(0, 2)}`;

  // ---- preparo por API: empresa com um produto e a Shopee falsa com um anúncio ----
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "shopee", empresa: "Shopee E2E", nome: "Dono Shopee", base: api }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const prod = await request.post(api + "/v1/produtos", { headers: h, data: { nome: "Camiseta Shopee", codigo: sku, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  await request.post(`${shopee}/__fake/reset`);
  await request.post(`${shopee}/__fake/loja`, { data: { id: loja, regiao: "BR" } });
  await request.post(`${shopee}/__fake/anuncios`, { data: [{ ExtID: `5${loja}`, Titulo: "Camiseta Shopee Tamanho M", SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- Canais: escolher a Shopee, autorizar a loja e voltar ----
  await page.goto("/canais");
  await expect(page.getByText("Nenhuma conta conectada")).toBeVisible();
  await page.getByTestId("conectar-conta").click();
  const janela = page.getByRole("dialog", { name: "Conectar uma conta de canal" });
  await janela.getByTestId("conectar-canal-shopee").click();
  await expect(janela.getByTestId("conectar-canal-shopee")).toHaveAttribute("aria-pressed", "true");
  await expect(janela).toContainText("Na Shopee, autorize a loja");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await janela.getByTestId("conectar-continuar").click();
  await expect(page).toHaveURL(/\/canais(\?|$)/, { timeout: 30_000 });
  await expect(page.getByText("Conta conectada.").first()).toBeVisible();
  const conta = page.getByTestId("conta-canal");
  await expect(conta).toHaveCount(1);
  await expect(conta).toContainText("Shopee");
  await expect(conta).toContainText(loja);
  await expect(conta).toHaveAttribute("data-situacao", "conectada");
  await expect(page.getByTestId("canal-shopee-livre")).toHaveCount(0);
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Anúncios: a importação da conexão liga a camiseta pelo SKU ----
  await page.goto("/canais/anuncios");
  const linhaA = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Camiseta Shopee Tamanho M" });
  await recarregarAte(page, () => expect(linhaA).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaA).toHaveCount(1);
  await expect(linhaA).toContainText("Camiseta Shopee");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Push assinado: o pedido chega pelo aviso e é buscado na Shopee (o corpo do push nunca é confiado) ----
  await request.post(`${shopee}/__fake/pedidos`, {
    data: [{
      ExtID: sn, ExtEnvioID: `PKG${sn}`, Status: "pago", CriadoEm: new Date().toISOString(), PagoEm: new Date().toISOString(), Total: "60.00", Frete: "0", Comprador: "comprador_e2e",
      Itens: [{ AnuncioExtID: `5${loja}`, SKU: sku, Qtd: 1, Preco: "60.00", Titulo: "Camiseta Shopee Tamanho M" }],
      Cliente: { Nome: "Maria Souza", Documento: "52998224725", Tipo: "PF", Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } },
    }],
  });
  const p1 = push(loja, sn, "READY_TO_SHIP");
  const semAssinatura = await request.post(`${api}/v1/canais/avisos/shopee`, { data: p1.corpo, headers: { "Content-Type": "application/json" } });
  expect(semAssinatura.status()).toBe(401);
  const adulterada = await request.post(`${api}/v1/canais/avisos/shopee`, { data: p1.corpo.replace(sn, "SN999"), headers: { "Content-Type": "application/json", Authorization: p1.assinatura } });
  expect(adulterada.status()).toBe(401);
  const ok = await request.post(`${api}/v1/canais/avisos/shopee`, { data: p1.corpo, headers: { "Content-Type": "application/json", Authorization: p1.assinatura } });
  expect(ok.status()).toBe(200);

  await page.goto("/canais/pedidos");
  await expect(page.getByRole("heading", { level: 1, name: "Pedidos dos canais" })).toBeVisible();
  const linhaP = page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: sn });
  // O push grava o pedido na hora e o detalhe (status, itens, total) chega depois, pela busca ao canal:
  // a lista não se atualiza sozinha, então recarrega até a linha mostrar o status.
  await recarregarAte(page, async () => {
    await expect(linhaP).toHaveCount(1, { timeout: 2000 });
    await expect(linhaP).toContainText("Pago", { timeout: 2000 });
  });
  await expect(linhaP).toHaveCount(1);
  await expect(linhaP).toContainText("Pago");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Status próprio: o comprador pede o cancelamento; o push avisa e a lista mostra o status da Shopee ----
  await request.post(`${shopee}/__fake/status`, { data: { pedido: sn, status: "em_cancelamento" } });
  const p2 = push(loja, sn, "IN_CANCEL");
  expect((await request.post(`${api}/v1/canais/avisos/shopee`, { data: p2.corpo, headers: { "Content-Type": "application/json", Authorization: p2.assinatura } })).status()).toBe(200);
  await recarregarAte(page, () => expect(linhaP).toContainText("Cancelamento solicitado", { timeout: 2000 }));
  await expect(linhaP).toContainText("Cancelamento solicitado");
  await linhaP.first().click();
  const detalhe = page.getByTestId("pedido-canal-detalhe");
  await expect(detalhe).toContainText(`Pedido ${sn}`);
  await expect(detalhe).toContainText("Cancelamento solicitado");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await detalhe.getByRole("button", { name: "Fechar" }).first().click();
  await expect(page.locator("aside.drawer.open")).toHaveCount(0);

  // ---- Configurações: o mapa de status da conta mostra os status da Shopee ----
  await page.goto("/canais/configuracoes");
  await expect(page.getByRole("heading", { level: 1, name: "Configurações" })).toBeVisible();
  const mapa = page.getByTestId("cfg-mapa");
  await expect(mapa).toContainText("Aguardando nota fiscal");
  await expect(mapa).toContainText("Cancelamento solicitado");
  await expect(page.getByTestId("cfg-fiscal")).toContainText("A Shopee solicita a nota");
  if (hasTouch) await verificaLayout(page, { formularios: true });
});
