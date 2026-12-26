import { createHmac } from "node:crypto";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { esperarFechamentoDasFolhas, recarregarAte } from "./helpers/esperas";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-04b: Shopify nos canais de venda. Fluxo inteiro contra a Shopify FALSA (api/cmd/shopifyfake, subida pela scripts/ci-local.sh; nunca a
// real): informar o endereço da loja, instalar pela autorização (retorno assinado com hmac), importar produtos, receber pedido por webhook
// assinado (e recusar o sem assinatura), acompanhar o envio, ver que a NF-e não vai ao canal e que a desinstalação desconecta a conta.
// Computador e perfis de toque.

const shop = process.env.E2E_SHOPIFY_URL ?? "";

// O mesmo segredo com que a scripts/ci-local.sh sobe a API e a Shopify falsa.
const SEGREDO = "segredo-do-aplicativo-shopify-falso";

test.skip(!shop, "sem E2E_SHOPIFY_URL (Shopify falsa): suba a pilha pela scripts/ci-local.sh");

let entrega = 0;
// Webhook como a Shopify o entrega: HMAC em base64 no cabeçalho, tópico, loja e id único da entrega.
function webhook(loja: string, topico: string, corpo: string) {
  entrega += 1;
  return {
    corpo,
    cab: {
      "Content-Type": "application/json",
      "X-Shopify-Hmac-Sha256": createHmac("sha256", SEGREDO).update(corpo).digest("base64"),
      "X-Shopify-Topic": topico,
      "X-Shopify-Shop-Domain": loja,
      "X-Shopify-Webhook-Id": `e2e-${Date.now()}-${entrega}`,
    },
  };
}
const pedidoCorpo = (id: string) => JSON.stringify({ id: Number(id), admin_graphql_api_id: `gid://shopify/Order/${id}` });

test("canais de venda: conectar a Shopify, importar produtos, pedido por webhook assinado, envio e desinstalação", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const loja = `e2e-${run}.myshopify.com`;
  const num = String(Date.now()).slice(-8);
  const sku = `SY-A-${run}`.toUpperCase();
  const pedido = `3${String(Date.now()).slice(-8)}`;

  // ---- preparo por API: empresa com um produto e a Shopify falsa com um produto ----
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "shopify", empresa: "Shopify E2E", nome: "Dono Shopify", base: api }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const prod = await request.post(api + "/v1/produtos", { headers: h, data: { nome: "Camiseta Shopify", codigo: sku, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  await request.post(`${shop}/__fake/reset`);
  await request.post(`${shop}/__fake/loja`, { data: { dominio: loja } });
  await request.post(`${shop}/__fake/anuncios`, { data: [{ ExtID: `5${num}`, Titulo: "Camiseta Shopify Tamanho M", SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- Canais: escolher a Shopify, informar a loja, instalar e voltar ----
  await page.goto("/canais");
  await expect(page.getByText("Nenhuma conta conectada")).toBeVisible();
  await page.getByTestId("conectar-conta").click();
  const janela = page.getByRole("dialog", { name: "Conectar uma conta de canal" });
  await janela.getByTestId("conectar-canal-shopify").click();
  await expect(janela.getByTestId("conectar-canal-shopify")).toHaveAttribute("aria-pressed", "true");
  await expect(janela).toContainText("Na Shopify, você instala o aplicativo");
  await expect(janela.getByTestId("conectar-continuar")).toBeDisabled(); // a loja é obrigatória
  await janela.getByTestId("conectar-dominio").fill(loja);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await janela.getByTestId("conectar-continuar").click();
  await expect(page).toHaveURL(/\/canais(\?|$)/, { timeout: 30_000 });
  await expect(page.getByText("Conta conectada.").first()).toBeVisible();
  const conta = page.getByTestId("conta-canal");
  await expect(conta).toHaveCount(1);
  await expect(conta).toContainText("Shopify");
  await expect(conta).toContainText(loja);
  await expect(conta).toHaveAttribute("data-situacao", "conectada");
  await expect(page.getByTestId("canal-shopify-livre")).toHaveCount(0);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  // os avisos de pedido foram cadastrados na loja
  const hooks: string[] = await (await request.get(`${shop}/__fake/avisos`)).json();
  expect(hooks.some((x) => x.startsWith("ORDERS_PAID "))).toBeTruthy();

  // ---- Anúncios: a importação da conexão liga a camiseta pelo SKU ----
  await page.goto("/canais/anuncios");
  const linhaA = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Camiseta Shopify Tamanho M" });
  await recarregarAte(page, () => expect(linhaA).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaA).toHaveCount(1);
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Webhook assinado: o pedido chega pelo aviso e é buscado na Shopify (o corpo nunca é confiado) ----
  await request.post(`${shop}/__fake/pedidos`, {
    data: [{
      ExtID: pedido, ExtEnvioID: `BR${pedido}`, Status: "pago", CriadoEm: new Date().toISOString(), PagoEm: new Date().toISOString(), Total: "60.00", Frete: "0", Comprador: "Maria Souza",
      Itens: [{ AnuncioExtID: `5${num}`, SKU: sku, Qtd: 1, Preco: "60.00", Titulo: "Camiseta Shopify Tamanho M" }],
      Cliente: { Nome: "Maria Souza", Documento: "52998224725", Tipo: "PF", Email: `maria.${run}@nitrous.test`, Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } },
    }],
  });
  const w1 = webhook(loja, "orders/paid", pedidoCorpo(pedido));
  const url = `${api}/v1/canais/avisos/shopify`;
  const { "X-Shopify-Hmac-Sha256": _hmac, ...semHmac } = w1.cab;
  expect((await request.post(url, { data: w1.corpo, headers: semHmac })).status()).toBe(401);
  expect((await request.post(url, { data: w1.corpo.replace(pedido, "1"), headers: w1.cab })).status()).toBe(401);
  expect((await request.post(url, { data: w1.corpo, headers: { ...w1.cab, "X-Shopify-Hmac-Sha256": "AAAA" } })).status()).toBe(401);
  expect((await request.post(url, { data: w1.corpo, headers: w1.cab })).status()).toBe(200);

  await page.goto("/canais/pedidos");
  await expect(page.getByRole("heading", { level: 1, name: "Pedidos dos canais" })).toBeVisible();
  const linhaP = page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: pedido });
  // a linha aparece já na reserva da importação (só o comprador, 0 itens) e é completada logo depois: recarrega até vir com a situação
  await recarregarAte(page, async () => {
    await expect(linhaP).toHaveCount(1, { timeout: 2000 });
    await expect(linhaP).toContainText("Pago", { timeout: 2000 });
  });
  await expect(linhaP).toHaveCount(1);
  await expect(linhaP).toContainText("Pago");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Envio: a loja marca o pedido como enviado; o webhook avisa e a lista acompanha ----
  await request.post(`${shop}/__fake/status`, { data: { pedido, status: "enviado" } });
  const w2 = webhook(loja, "orders/fulfilled", pedidoCorpo(pedido));
  expect((await request.post(url, { data: w2.corpo, headers: w2.cab })).status()).toBe(200);
  await recarregarAte(page, () => expect(linhaP).toContainText("Enviado", { timeout: 2000 }));
  await expect(linhaP).toContainText("Enviado");
  // abre pelo número do pedido: o meio da linha pode cair no link da venda (coluna «Venda»), que leva à venda e não à gaveta
  await linhaP.first().getByText(pedido, { exact: true }).first().click();
  const detalhe = page.getByTestId("pedido-canal-detalhe");
  await expect(detalhe).toContainText(`Pedido ${pedido}`);
  await expect(page.getByTestId("pedido-enviar-nfe")).toHaveCount(0); // a Shopify não recebe a nota
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await detalhe.getByRole("button", { name: "Fechar" }).first().click();
  await expect(page.locator("aside.drawer.open")).toHaveCount(0);

  // ---- Configurações: sem intermediador nem envio da nota ao canal ----
  await esperarFechamentoDasFolhas(page);
  await page.goto("/canais/configuracoes");
  await expect(page.getByRole("heading", { level: 1, name: "Configurações" })).toBeVisible();
  const fiscal = page.getByTestId("cfg-fiscal");
  await expect(fiscal).toContainText("A Shopify é a loja do próprio vendedor");
  await expect(fiscal).not.toContainText("Intermediador do canal");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Privacidade e desinstalação: shop/redact com assinatura errada é recusado; app/uninstalled desconecta a conta e apaga o token ----
  const redact = webhook(loja, "shop/redact", JSON.stringify({ shop_id: 954889, shop_domain: loja }));
  expect((await request.post(url, { data: redact.corpo, headers: { ...redact.cab, "X-Shopify-Hmac-Sha256": "AAAA" } })).status()).toBe(401);
  const sai = webhook(loja, "app/uninstalled", JSON.stringify({ id: 954889, domain: loja }));
  expect((await request.post(url, { data: sai.corpo, headers: sai.cab })).status()).toBe(200);
  await expect.poll(async () => ((await get("/canais/contas")) as { situacao: string }[]).filter((c) => c.situacao === "conectada").length, { intervals: [2500], timeout: 12 * 2500 }).toBe(0);
});
