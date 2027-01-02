import { createHmac } from "node:crypto";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { recarregarAte } from "./helpers/esperas";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-04c: Tray nos canais de venda. Fluxo inteiro contra a Tray FALSA (api/cmd/trayfake, subida pela scripts/ci-local.sh; nunca a real):
// informar o endereço da loja, autorizar (retorno sem assinatura, conferido contra a loja), importar produtos, receber pedido por
// notificação (formulário sem assinatura; só vale com a chave da URL de avisos), acompanhar o envio e ver que a NF-e não vai ao canal.
// Computador e perfis de toque.

const tray = process.env.E2E_TRAY_URL ?? "";

// O mesmo segredo-base com que a scripts/ci-local.sh sobe a API (NITROUS_TRAY_AVISOS_SEGREDO): a Tray não assina os avisos; cada conta tem
// a sua chave na URL cadastrada (HMAC-SHA256 do id da loja), como em tray.ChaveDaContaCom.
const SEGREDO = "segredo-base-dos-avisos-da-tray-falsa-0123456789";
const chaveDaConta = (conta: string) => createHmac("sha256", SEGREDO).update(`tray-avisos|${conta}`).digest("hex");

test.skip(!tray, "sem E2E_TRAY_URL (Tray falsa): suba a pilha pela scripts/ci-local.sh");

// Notificação como a Tray a entrega: formulário (seller_id, scope_id, scope_name, act, app_code, url_notification), sem assinatura.
const notificacao = (loja: string, id: string, escopo = "order", acao = "update") => ({ seller_id: loja, scope_id: id, scope_name: escopo, act: acao, app_code: "9999", url_notification: "https://api.nitrous.test/v1/canais/avisos/tray" });

test("canais de venda: conectar a Tray, importar produtos, pedido por notificação com a chave da URL e envio", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const loja = `e2e-${run}.commercesuite.com.br`;
  const lojaID = String(Date.now()).slice(-9);
  const num = String(Date.now()).slice(-8);
  const sku = `TY-A-${run}`.toUpperCase();
  const pedido = `3${String(Date.now()).slice(-8)}`;

  // ---- preparo por API: empresa com um produto e a Tray falsa com um produto ----
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "tray", empresa: "Tray E2E", nome: "Dono Tray", base: api }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const prod = await request.post(api + "/v1/produtos", { headers: h, data: { nome: "Camiseta Tray", codigo: sku, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  await request.post(`${tray}/__fake/reset`);
  await request.post(`${tray}/__fake/loja`, { data: { id: lojaID } });
  await request.post(`${tray}/__fake/anuncios`, { data: [{ ExtID: `5${num}`, Titulo: "Camiseta Tray Tamanho M", SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- Canais: escolher a Tray, informar a loja, autorizar e voltar ----
  await page.goto("/canais");
  await expect(page.getByText("Nenhuma conta conectada")).toBeVisible();
  await page.getByTestId("conectar-conta").click();
  const janela = page.getByRole("dialog", { name: "Conectar uma conta de canal" });
  await janela.getByTestId("conectar-canal-tray").click();
  await expect(janela.getByTestId("conectar-canal-tray")).toHaveAttribute("aria-pressed", "true");
  await expect(janela).toContainText("Na Tray, você instala o aplicativo");
  await expect(janela.getByTestId("conectar-continuar")).toBeDisabled(); // a loja é obrigatória
  await janela.getByTestId("conectar-dominio").fill(loja);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await janela.getByTestId("conectar-continuar").click();
  await expect(page).toHaveURL(/\/canais(\?|$)/, { timeout: 30_000 });
  await expect(page.getByText("Conta conectada.").first()).toBeVisible();
  const conta = page.getByTestId("conta-canal");
  await expect(conta).toHaveCount(1);
  await expect(conta).toContainText("Tray");
  await expect(conta).toContainText(loja);
  await expect(conta).toHaveAttribute("data-situacao", "conectada");
  await expect(page.getByTestId("canal-tray-livre")).toHaveCount(0);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  // ---- Anúncios: a importação da conexão liga a camiseta pelo SKU ----
  await page.goto("/canais/anuncios");
  const linhaA = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Camiseta Tray Tamanho M" });
  await recarregarAte(page, () => expect(linhaA).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaA).toHaveCount(1);
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Notificação sem assinatura: só vale com a chave da URL; o pedido é buscado na Tray (o corpo nunca é confiado) ----
  await request.post(`${tray}/__fake/pedidos`, {
    data: [{
      ExtID: pedido, ExtEnvioID: `BR${pedido}`, Status: "pago", CriadoEm: new Date().toISOString(), PagoEm: new Date().toISOString(), Total: "60.00", Frete: "0", Comprador: "Maria Souza",
      Itens: [{ AnuncioExtID: `5${num}`, SKU: sku, Qtd: 1, Preco: "60.00", Titulo: "Camiseta Tray Tamanho M" }],
      Cliente: { Nome: "Maria Souza", Documento: "52998224725", Tipo: "PF", Email: `maria.${run}@nitrous.test`, Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } },
    }],
  });
  const url = `${api}/v1/canais/avisos/tray`;
  const comChave = `${url}?conta=${lojaID}&chave=${chaveDaConta(lojaID)}`;
  const form = notificacao(lojaID, pedido);
  expect((await request.post(url, { form })).status()).toBe(401); // sem a chave da URL
  expect((await request.post(`${url}?conta=${lojaID}&chave=chave-errada-errada-errada`, { form })).status()).toBe(401);
  expect((await request.post(`${url}?conta=${lojaID}&chave=${chaveDaConta("999")}`, { form })).status()).toBe(401); // chave de outra conta
  expect((await request.post(url, { form, headers: { "X-Nitrous-Consulta": `conta=${lojaID}&chave=${chaveDaConta(lojaID)}` } })).status()).toBe(401); // cabeçalho forjado não vale
  expect((await request.post(comChave, { form: { scope_id: pedido } })).status()).toBe(401); // sem scope_name
  expect((await request.post(comChave, { form })).status()).toBe(200);

  await page.goto("/canais/pedidos");
  await expect(page.getByRole("heading", { level: 1, name: "Pedidos dos canais" })).toBeVisible();
  const linhaP = page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: pedido });
  // a linha aparece já na reserva da importação (só o comprador) e é completada logo depois: recarrega até vir com a situação
  await recarregarAte(page, async () => {
    await expect(linhaP).toHaveCount(1, { timeout: 2000 });
    await expect(linhaP).toContainText("Pago", { timeout: 2000 });
  });
  await expect(linhaP).toHaveCount(1);
  await expect(linhaP).toContainText("Pago");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Envio: a loja marca o pedido como enviado; a notificação avisa e a lista acompanha ----
  await request.post(`${tray}/__fake/status`, { data: { pedido, status: "enviado" } });
  expect((await request.post(comChave, { form: notificacao(lojaID, pedido) })).status()).toBe(200);
  await recarregarAte(page, () => expect(linhaP).toContainText("Enviado", { timeout: 2000 }));
  await expect(linhaP).toContainText("Enviado");
  await linhaP.first().click();
  const detalhe = page.getByTestId("pedido-canal-detalhe");
  await expect(detalhe).toContainText(`Pedido ${pedido}`);
  await expect(page.getByTestId("pedido-enviar-nfe")).toHaveCount(0); // a Tray não recebe a nota
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await detalhe.getByRole("button", { name: "Fechar" }).first().click();
  await expect(page.locator("aside.drawer.open")).toHaveCount(0);

  // ---- Configurações: sem intermediador nem envio da nota ao canal ----
  await page.goto("/canais/configuracoes");
  await expect(page.getByRole("heading", { level: 1, name: "Configurações" })).toBeVisible();
  const fiscal = page.getByTestId("cfg-fiscal");
  await expect(fiscal).toContainText("A Tray é a loja do próprio vendedor");
  await expect(fiscal).not.toContainText("Intermediador do canal");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Outros escopos são aceitos e ignorados; a conta segue conectada ----
  expect((await request.post(comChave, { form: notificacao(lojaID, "1", "product", "update") })).status()).toBe(200);
  const contas: { situacao: string; canal: string }[] = await get("/canais/contas");
  expect(contas.filter((c) => c.canal === "tray" && c.situacao === "conectada")).toHaveLength(1);
});
