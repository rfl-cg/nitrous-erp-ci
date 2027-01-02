import { createHmac } from "node:crypto";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { verificaLayout } from "./helpers/layout";
import { recarregarAte } from "./helpers/esperas";
import { entrar } from "./helpers/empresa";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-05: Magalu nos canais de venda. Fluxo inteiro contra o Magalu FALSO (api/cmd/magalufake, subido pela scripts/ci-local.sh; nunca o
// real): card na Central e em Canais, conectar pelo ID Magalu (state de ida e volta, code), importar SKUs, receber pedido por webhook v1
// assinado (e recusar o sem assinatura ou com hora velha), cancelamento e as configurações. Computador e perfis de toque.

const magalu = process.env.E2E_MAGALU_URL ?? "";

// Os mesmos valores com que a scripts/ci-local.sh sobe a API e o Magalu falso.
const SEGREDO_WEBHOOK = "segredo-do-webhook-magalu-falso";

test.skip(!magalu, "sem E2E_MAGALU_URL (Magalu falso): suba a pilha pela scripts/ci-local.sh");
usaFakesDosCanais(); // um spec de canais por vez: os falsos têm estado único

// data-real: o aviso leva a hora de agora (o servidor recusa fora da tolerância de 5 min)
function webhook(loja: string, pedido: string, hora = Math.floor(Date.now() / 1000), segredo = SEGREDO_WEBHOOK) {
  const corpo = JSON.stringify({ tenant_id: loja, topic: "order", data: { status: "UPDATE", params: { code: pedido }, resource: `/seller/v1/orders/${pedido}` } });
  const ts = String(hora);
  const assinatura = "sha256=" + createHmac("sha256", segredo).update(`${ts}.${corpo}`).digest("hex");
  return { corpo, cab: { "Content-Type": "application/json", "X-Timestamp": ts, "X-Signature-256": assinatura } };
}

test("canais de venda: conectar o Magalu, importar SKUs, pedido por webhook assinado e cancelamento", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const loja = `mg-${String(Date.now()).slice(-8)}`;
  const sku = `MG-A-${run}`.toUpperCase();
  const codigo = `MG${String(Date.now()).slice(-9)}${info.project.name.replace(/[^0-9]/g, "").slice(0, 2)}`;

  // ---- preparo por API: empresa com um produto e o Magalu falso com um SKU ----
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "magalu", empresa: "Magalu E2E", nome: "Dono Magalu", base: api }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const prod = await request.post(api + "/v1/produtos", { headers: h, data: { nome: "Camiseta Magalu", codigo: sku, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  await request.post(`${magalu}/__fake/reset`);
  await request.post(`${magalu}/__fake/loja`, { data: { id: loja, tipo: "PJ" } });
  await request.post(`${magalu}/__fake/anuncios`, { data: [{ ExtID: `SKU${loja}`, Titulo: "Camiseta Magalu Tamanho M", SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- Canais: o Magalu aparece como disponível; escolher, autorizar a loja e voltar ----
  await page.goto("/canais");
  await expect(page.getByText("Nenhuma conta conectada")).toBeVisible();
  await page.getByTestId("conectar-conta").click();
  const janela = page.getByRole("dialog", { name: "Conectar uma conta de canal" });
  await janela.getByTestId("conectar-canal-magalu").click();
  await expect(janela.getByTestId("conectar-canal-magalu")).toHaveAttribute("aria-pressed", "true");
  await expect(janela).toContainText("Entre com o seu ID Magalu");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await janela.getByTestId("conectar-continuar").click();
  await expect(page).toHaveURL(/\/canais(\?|$)/, { timeout: 30_000 });
  await expect(page.getByText("Conta conectada.").first()).toBeVisible();
  const conta = page.getByTestId("conta-canal");
  await expect(conta).toHaveCount(1);
  await expect(conta).toContainText("Magalu");
  await expect(conta).toContainText(loja);
  await expect(conta).toHaveAttribute("data-situacao", "conectada");
  await expect(page.getByTestId("canal-magalu-livre")).toHaveCount(0);
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Anúncios: a importação da conexão liga a camiseta pelo SKU ----
  await page.goto("/canais/anuncios");
  const linhaA = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Camiseta Magalu Tamanho M" });
  await recarregarAte(page, () => expect(linhaA).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaA).toHaveCount(1);
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Webhook assinado: o pedido chega pelo aviso e é buscado no Magalu (o corpo nunca é confiado) ----
  await request.post(`${magalu}/__fake/pedidos`, {
    data: [{
      // data-real: o pedido falso é de agora (a consulta do canal olha o que mudou desde a última rodada)
      ExtID: codigo, ExtEnvioID: `D${codigo}`, Status: "pago", CriadoEm: new Date().toISOString(), PagoEm: new Date().toISOString(), Total: "60.00", Frete: "0", Comprador: "comprador_e2e",
      Itens: [{ AnuncioExtID: `SKU${loja}`, SKU: sku, Qtd: 1, Preco: "60.00", Titulo: "Camiseta Magalu Tamanho M" }],
      Cliente: { Nome: "Maria Souza", Documento: "52998224725", Tipo: "PF", Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } },
    }],
  });
  const w1 = webhook(loja, codigo);
  expect((await request.post(`${api}/v1/canais/avisos/magalu`, { data: w1.corpo, headers: { "Content-Type": "application/json" } })).status()).toBe(401);
  expect((await request.post(`${api}/v1/canais/avisos/magalu`, { data: w1.corpo.replace(codigo, "MG999"), headers: w1.cab })).status()).toBe(401);
  const velho = webhook(loja, codigo, Math.floor(Date.now() / 1000) - 3600); // data-real: aviso de uma hora atrás
  expect((await request.post(`${api}/v1/canais/avisos/magalu`, { data: velho.corpo, headers: velho.cab })).status()).toBe(401);
  const outro = webhook(loja, codigo, undefined, "outro-segredo");
  expect((await request.post(`${api}/v1/canais/avisos/magalu`, { data: outro.corpo, headers: outro.cab })).status()).toBe(401);
  expect((await request.post(`${api}/v1/canais/avisos/magalu`, { data: w1.corpo, headers: w1.cab })).status()).toBe(200);

  await page.goto("/canais/pedidos");
  await expect(page.getByRole("heading", { level: 1, name: "Pedidos dos canais" })).toBeVisible();
  const linhaP = page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: codigo });
  await recarregarAte(page, () => expect(linhaP).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaP).toHaveCount(1);
  await expect(linhaP).toContainText("Pago");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Cancelamento no Magalu: o aviso chega e a lista mostra o pedido cancelado ----
  await request.post(`${magalu}/__fake/status`, { data: { pedido: codigo, status: "cancelado" } });
  // o aviso do cancelamento leva outra hora (+1 s): a chave de dedupe do Magalu é hora + corpo, e o corpo é o mesmo do primeiro aviso;
  // com os dois no mesmo segundo (a lista aparece em menos de 1 s) o segundo seria um reenvio repetido e o cancelamento nunca entraria
  const w2 = webhook(loja, codigo, Math.floor(Date.now() / 1000) + 1); // data-real: aviso de agora, dentro da tolerância de 5 min
  expect((await request.post(`${api}/v1/canais/avisos/magalu`, { data: w2.corpo, headers: w2.cab })).status()).toBe(200);
  await recarregarAte(page, () => expect(linhaP).toContainText("Cancelado", { timeout: 2000 }));
  await expect(linhaP).toContainText("Cancelado");
  await linhaP.first().click();
  const detalhe = page.getByTestId("pedido-canal-detalhe");
  await expect(detalhe).toContainText(`Pedido ${codigo}`);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await detalhe.getByRole("button", { name: "Fechar" }).first().click();
  await expect(page.locator("aside.drawer.open")).toHaveCount(0);

  // ---- Configurações: a conta do Magalu mostra as dicas do canal ----
  await page.goto("/canais/configuracoes");
  await expect(page.getByRole("heading", { level: 1, name: "Configurações" })).toBeVisible();
  await expect(page.getByTestId("cfg-fiscal")).toContainText("O Magalu recebe o XML da nota");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Central de integrações: o cartão do Magalu leva às Canais de venda ----
  await page.goto("/configuracoes/integracoes");
  await expect(page.getByText("Magalu").first()).toBeVisible();
  if (hasTouch) await verificaLayout(page, { formularios: true });
});
