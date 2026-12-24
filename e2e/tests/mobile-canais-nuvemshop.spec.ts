import { createHmac } from "node:crypto";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { aplicarTema, TEMAS, verificaLayout } from "./helpers/layout";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { esperarFechamentoDasFolhas, recarregarAte } from "./helpers/esperas";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-04: Nuvemshop nos canais de venda. Fluxo inteiro contra a Nuvemshop FALSA (api/cmd/nuvemshopfake, subida pela scripts/ci-local.sh;
// nunca a real): conectar a loja pela autorização (state na URL, retorno com code), importar produtos, receber pedido por webhook
// assinado (e recusar o sem assinatura), acompanhar o envio e ver que a NF-e não vai ao canal. Computador e perfis de toque.

const nuvem = process.env.E2E_NUVEMSHOP_URL ?? "";

// O mesmo segredo com que a scripts/ci-local.sh sobe a API e a Nuvemshop falsa.
const SEGREDO = "segredo-do-aplicativo-nuvemshop-falso";

test.skip(!nuvem, "sem E2E_NUVEMSHOP_URL (Nuvemshop falsa): suba a pilha pela scripts/ci-local.sh");

function webhook(loja: string, evento: string, id: string) {
  const corpo = JSON.stringify({ store_id: Number(loja), event: evento, id: Number(id) });
  return { corpo, assinatura: createHmac("sha256", SEGREDO).update(corpo).digest("hex") };
}

test("canais de venda: conectar a Nuvemshop, importar produtos, pedido por webhook assinado e envio", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const loja = `7${String(Date.now()).slice(-8)}`;
  const sku = `NS-A-${run}`.toUpperCase();
  const pedido = `3${String(Date.now()).slice(-8)}`;

  // ---- preparo por API: empresa com um produto e a Nuvemshop falsa com um produto ----
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "nuvemshop", empresa: "Nuvemshop E2E", nome: "Dono Nuvemshop", base: api }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const prod = await request.post(api + "/v1/produtos", { headers: h, data: { nome: "Camiseta Nuvemshop", codigo: sku, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  await request.post(`${nuvem}/__fake/reset`);
  await request.post(`${nuvem}/__fake/loja`, { data: { id: loja } });
  await request.post(`${nuvem}/__fake/anuncios`, { data: [{ ExtID: `5${loja}`, Titulo: "Camiseta Nuvemshop Tamanho M", SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- Canais: escolher a Nuvemshop, autorizar a loja e voltar ----
  await page.goto("/canais");
  await expect(page.getByText("Nenhuma conta conectada")).toBeVisible();
  await page.getByTestId("conectar-conta").click();
  const janela = page.getByRole("dialog", { name: "Conectar uma conta de canal" });
  await janela.getByTestId("conectar-canal-nuvemshop").click();
  await expect(janela.getByTestId("conectar-canal-nuvemshop")).toHaveAttribute("aria-pressed", "true");
  await expect(janela).toContainText("Na Nuvemshop, você instala o aplicativo");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await janela.getByTestId("conectar-continuar").click();
  await expect(page).toHaveURL(/\/canais(\?|$)/, { timeout: 30_000 });
  await expect(page.getByText("Conta conectada.").first()).toBeVisible();
  const conta = page.getByTestId("conta-canal");
  await expect(conta).toHaveCount(1);
  await expect(conta).toContainText("Nuvemshop");
  await expect(conta).toContainText(loja);
  await expect(conta).toHaveAttribute("data-situacao", "conectada");
  await expect(page.getByTestId("canal-nuvemshop-livre")).toHaveCount(0);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  // os avisos de pedido foram cadastrados na loja
  const hooks: string[] = await (await request.get(`${nuvem}/__fake/webhooks`)).json();
  expect(hooks.some((x) => x.startsWith("order/paid "))).toBeTruthy();

  // ---- Anúncios: a importação da conexão liga a camiseta pelo SKU ----
  await page.goto("/canais/anuncios");
  const linhaA = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Camiseta Nuvemshop Tamanho M" });
  await recarregarAte(page, () => expect(linhaA).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaA).toHaveCount(1);
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- Webhook assinado: o pedido chega pelo aviso e é buscado na Nuvemshop (o corpo nunca é confiado) ----
  await request.post(`${nuvem}/__fake/pedidos`, {
    data: [{
      ExtID: pedido, ExtEnvioID: `BR${pedido}`, Status: "pago", CriadoEm: new Date().toISOString(), PagoEm: new Date().toISOString(), Total: "60.00", Frete: "0", Comprador: "Maria Souza",
      Itens: [{ AnuncioExtID: `5${loja}`, SKU: sku, Qtd: 1, Preco: "60.00", Titulo: "Camiseta Nuvemshop Tamanho M" }],
      Cliente: { Nome: "Maria Souza", Documento: "52998224725", Tipo: "PF", Email: `maria.${run}@nitrous.test`, Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } },
    }],
  });
  const w1 = webhook(loja, "order/paid", pedido);
  const url = `${api}/v1/canais/avisos/nuvemshop`;
  const semAssinatura = await request.post(url, { data: w1.corpo, headers: { "Content-Type": "application/json" } });
  expect(semAssinatura.status()).toBe(401);
  const adulterado = await request.post(url, { data: w1.corpo.replace(pedido, "1"), headers: { "Content-Type": "application/json", "X-Linkedstore-Hmac-Sha256": w1.assinatura } });
  expect(adulterado.status()).toBe(401);
  const ok = await request.post(url, { data: w1.corpo, headers: { "Content-Type": "application/json", "X-Linkedstore-Hmac-Sha256": w1.assinatura } });
  expect(ok.status()).toBe(200);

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
  await request.post(`${nuvem}/__fake/status`, { data: { pedido, status: "enviado" } });
  const w2 = webhook(loja, "order/fulfilled", pedido);
  expect((await request.post(url, { data: w2.corpo, headers: { "Content-Type": "application/json", "X-Linkedstore-Hmac-Sha256": w2.assinatura } })).status()).toBe(200);
  await recarregarAte(page, () => expect(linhaP).toContainText("Enviado", { timeout: 2000 }));
  await expect(linhaP).toContainText("Enviado");
  // abre pelo número do pedido: o meio da linha pode cair no link da venda (coluna «Venda»), que leva à venda e não à gaveta
  await linhaP.first().getByText(pedido, { exact: true }).first().click();
  const detalhe = page.getByTestId("pedido-canal-detalhe");
  await expect(detalhe).toContainText(`Pedido ${pedido}`);
  await expect(page.getByTestId("pedido-enviar-nfe")).toHaveCount(0); // a Nuvemshop não recebe a nota
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await detalhe.getByRole("button", { name: "Fechar" }).first().click();
  await expect(page.locator("aside.drawer.open")).toHaveCount(0);

  // ---- Configurações: sem intermediador nem envio da nota ao canal ----
  await esperarFechamentoDasFolhas(page);
  await page.goto("/canais/configuracoes");
  await expect(page.getByRole("heading", { level: 1, name: "Configurações" })).toBeVisible();
  const fiscal = page.getByTestId("cfg-fiscal");
  await expect(fiscal).toContainText("A Nuvemshop é a loja do próprio vendedor");
  await expect(fiscal).not.toContainText("Intermediador do canal");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- LGPD: o consumidor pede os dados pelo canal; o aviso crítico do sino leva à tela, com o prazo, a exportação e a entrega ----
  const consumidor = { id: 77, email: "consumidora@nitrous.test", identification: "52998224725" };
  const pedirDados = JSON.stringify({ store_id: Number(loja), event: "customers/data_request", customer: consumidor, orders_requested: [Number(pedido)], data_request: { id: Number(loja) } });
  const assinado = await request.post(url, { data: pedirDados, headers: { "Content-Type": "application/json", "X-Linkedstore-Hmac-Sha256": createHmac("sha256", SEGREDO).update(pedirDados).digest("hex") } });
  expect(assinado.status()).toBe(200);
  await expect.poll(async () => (await get("/canais/privacidade")).length, { timeout: 60_000 }).toBe(1);

  await page.goto("/canais");
  await expect(page.getByTestId("canais-privacidade-aviso")).toContainText("1 pedido de dados de consumidor a entregar");
  const aviso = page.getByTestId("sino-aviso").filter({ hasText: "Pedido de dados de um consumidor" });
  await recarregarAte(page, async () => {
    await page.getByTestId("sino").click();
    await expect(aviso).toBeVisible({ timeout: 3000 });
  });
  await aviso.click();
  await expect(page).toHaveURL(/\/canais\/privacidade$/);
  await expect(page.getByRole("heading", { level: 1, name: "Dados de consumidores" })).toBeVisible();
  const solicitacao = page.getByTestId("privacidade-canal-item");
  await expect(solicitacao).toHaveCount(1);
  await expect(solicitacao).toContainText("Nuvemshop");
  await expect(solicitacao).toContainText("A entregar");
  await expect(solicitacao).toContainText("faltam 15 dias");
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    if (hasTouch) await verificaLayout(page, { formularios: true, conteudo: "[data-testid=privacidade-canal-item]" });
  }
  const [arquivo] = await Promise.all([page.waitForEvent("download"), solicitacao.getByTestId("privacidade-canal-baixar").click()]);
  expect(arquivo.suggestedFilename()).toContain("dados-consumidor-nuvemshop-");
  await solicitacao.getByTestId("privacidade-canal-entregar").click();
  await page.getByRole("dialog", { name: "Marcar como entregue?" }).getByRole("button", { name: "Marcar como entregue" }).click();
  await expect(solicitacao).toContainText("Entregue");
  await expect(solicitacao).toContainText("(no prazo)");
  await expect(solicitacao.getByTestId("privacidade-canal-entregar")).toHaveCount(0);
  await page.goto("/canais");
  await expect(conta).toHaveCount(1);
  await expect(page.getByTestId("canais-privacidade-aviso")).toHaveCount(0);

  // quem só vê os canais abre o endereço e lê a permissão que falta (não a de ver, que já tem)
  const soVe = emailUnico("nuvemshop.sove", info);
  const grupo = await request.post(api + "/v1/grupos-acesso", { headers: h, data: { nome: "Só vê canais", permissoes: ["canais.ver"] } });
  expect(grupo.ok(), await grupo.text()).toBeTruthy();
  const func = await request.post(api + "/v1/funcionarios", { headers: h, data: { nome: "Vera Só Vê", email: soVe, lojas: [lojas[0].id], acesso: { permitir: true, grupo_id: (await grupo.json()).id, senha: SENHA } } });
  expect(func.ok(), await func.text()).toBeTruthy();
  await entrar(page, soVe, { aguardarSaida: true });
  await page.goto("/canais/privacidade");
  await expect(page.getByText("Conectar e desconectar contas de canais de venda")).toBeVisible();
  await expect(page.getByTestId("privacidade-canal-item")).toHaveCount(0);
});
