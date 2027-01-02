import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { verificaLayout } from "./helpers/layout";
import { recarregarAte } from "./helpers/esperas";
import { hoje as hojeBR } from "./datas";
import { entrar } from "./helpers/empresa";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { cobrarNaMaquininha, confirmarMaquininha } from "./helpers/maquininha";

// CV-11: tarifas e repasses dos canais de venda. Fluxo inteiro contra o Mercado Livre FALSO (api/cmd/mlfake, subido pela scripts/ci-local.sh;
// nunca o real) e uma planilha FICTÍCIA do relatório de liberações do Mercado Pago: conectar, importar um pedido, ver o repasse previsto
// e as tarifas, importar a planilha (a liberação casa com o pedido e entra na Conciliação), reenviar o mesmo arquivo sem duplicar e
// conciliar o repasse (baixa do recebimento com a tarifa). Computador e perfis de toque.

const ml = process.env.E2E_ML_URL ?? "";

test.skip(!ml, "sem E2E_ML_URL (Mercado Livre falso): suba a pilha pela scripts/ci-local.sh");
usaFakesDosCanais(); // um spec de canais por vez: os falsos têm estado único

test("canais de venda: tarifas, relatório de liberações do Mercado Pago importado e repasse conciliado", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const vendedor = `7${String(Date.now()).slice(-8)}`;
  const sku = `CV11-${run}`.toUpperCase();
  const ext = `33${String(Date.now()).slice(-8)}`;

  // ---- preparo por API: empresa, um produto, uma conta bancária e o Mercado Livre falso com um anúncio e um pedido pago ----
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "repasses", empresa: "Repasses E2E", nome: "Dono Repasses", base: api }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const prod = await request.post(api + "/v1/produtos", { headers: h, data: { nome: "Camiseta Repasses", codigo: sku, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  const banco = await request.post(api + "/v1/financeiro/contas-bancarias", { headers: h, data: { nome: "Mercado Pago E2E", saldo_inicial: "0" } });
  expect(banco.ok(), await banco.text()).toBeTruthy();
  await request.post(`${ml}/__fake/reset`);
  await request.post(`${ml}/__fake/vendedor`, { data: { id: vendedor, tipo: "PJ" } });
  await request.post(`${ml}/__fake/anuncios`, { data: [{ ExtID: `MLB${vendedor}1`, Titulo: "Camiseta Repasses Tamanho M", SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 }] });
  await request.post(`${ml}/__fake/pedidos`, {
    data: [{
      ExtID: ext, Status: "pago", CriadoEm: new Date().toISOString(), PagoEm: new Date().toISOString(), Total: "60.00", Comprador: "COMPRADOR.E2E", Frete: "0", Comissao: "7.20",
      Itens: [{ AnuncioExtID: `MLB${vendedor}1`, SKU: sku, Qtd: 1, Preco: "60.00", Titulo: "Camiseta Repasses Tamanho M" }],
      Cliente: { Nome: "Maria Souza", Documento: "52998224725", Tipo: "PF", Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } },
    }],
  });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- conectar a conta e importar o pedido ----
  await page.goto("/canais");
  await page.getByTestId("conectar-conta").click();
  await page.getByRole("dialog", { name: "Conectar uma conta de canal" }).getByTestId("conectar-continuar").click();
  await expect(page).toHaveURL(/\/canais(\?|$)/, { timeout: 30_000 });
  await expect(page.getByTestId("conta-canal")).toHaveCount(1);
  await page.goto("/canais/anuncios");
  const linhaA = page.locator('[data-testid="anuncio-linha"], .lista-cartao').filter({ hasText: "Camiseta Repasses Tamanho M" });
  await recarregarAte(page, () => expect(linhaA).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaA).toHaveCount(1);
  await page.goto("/canais/pedidos");
  // espera a API aceitar o pedido de importação: o pedido já pode estar na lista (trazido sozinho na conexão, ainda sem vínculo) e sair
  // da tela com o POST no ar o aborta, sem a nova tentativa que o liga ao produto e gera o repasse
  const aceito = page.waitForResponse((r) => r.url().endsWith("/v1/canais/pedidos/importar") && r.request().method() === "POST");
  await page.getByTestId("importar-pedidos").click();
  expect((await aceito).status()).toBe(202);
  const linhaP = page.locator('[data-testid="pedido-canal-linha"], .lista-cartao').filter({ hasText: ext });
  await recarregarAte(page, () => expect(linhaP).toHaveCount(1, { timeout: 2000 }));
  await expect(linhaP).toHaveCount(1);

  // ---- Tarifas e repasses: o repasse previsto pelo líquido (60,00 - comissão 7,20 = 52,80) ----
  await page.goto("/canais/repasses");
  await expect(page.getByRole("heading", { level: 1, name: "Tarifas e repasses" })).toBeVisible();
  const linha = page.locator('[data-testid="repasse-linha"], .lista-cartao').filter({ hasText: ext });
  // o pedido aparece na lista antes de virar venda (e ganhar o repasse): recarrega até chegar
  await recarregarAte(page, () => expect(linha).toHaveCount(1, { timeout: 2000 }));
  await expect(linha).toHaveCount(1);
  await expect(linha).toContainText("A receber");
  await expect(linha).toContainText("52,80");
  await expect(page.getByTestId("resumo-tarifas")).toContainText("7,20");
  await expect(page.getByTestId("resumo-previsto")).toContainText("52,80");
  await expect(linha.getByTestId("repasse-conciliar")).toHaveCount(0); // ainda não foi liberado
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- importar o relatório de liberações do Mercado Pago (planilha fictícia) ----
  const hoje = hojeBR();
  const csv = `DATE;SOURCE_ID;EXTERNAL_REFERENCE;RECORD_TYPE;DESCRIPTION;NET_CREDIT_AMOUNT;NET_DEBIT_AMOUNT;GROSS_AMOUNT;MP_FEE_AMOUNT;PAYMENT_METHOD\n${hoje};8000001;${ext};release;payment;52,80;0,00;60,00;0,00;account_money\n${hoje};5550001;;payout;withdrawal;0,00;10,00;0,00;0,00;\n`;
  await page.getByTestId("repasses-importar").click();
  const janela = page.getByRole("dialog", { name: /Importar relatório de liberações/ });
  await expect(janela).toContainText("Liberações de dinheiro");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await janela.getByTestId("repasses-importar-arquivo").setInputFiles({ name: "liberacoes.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
  await janela.getByTestId("repasses-importar-enviar").click();
  const res = janela.getByTestId("repasses-importar-resultado");
  await expect(res).toContainText("1 vinculadas a pedidos");
  await expect(res).toContainText("2 novas na Conciliação");
  // o diálogo tem DOIS botões chamados «Fechar» (o ícone do cabeçalho, só com aria-label, e o botão de texto): o filtro por texto pega o do rodapé
  await janela.getByRole("button", { name: "Fechar", exact: true }).filter({ hasText: "Fechar" }).click();
  await expect(linha).toContainText("Recebido");
  await expect(linha.getByTestId("repasse-conciliar")).toHaveCount(1);
  await expect(page.getByTestId("resumo-a-conciliar")).toContainText("52,80");

  // o mesmo arquivo de novo: reconhecido, nada se repete
  await page.getByTestId("repasses-importar").click();
  const janela2 = page.getByRole("dialog", { name: /Importar relatório de liberações/ });
  await janela2.getByTestId("repasses-importar-arquivo").setInputFiles({ name: "liberacoes-de-novo.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
  await janela2.getByTestId("repasses-importar-enviar").click();
  await expect(janela2.getByTestId("repasses-importar-resultado")).toContainText("já tinha sido importado");
  await janela2.getByRole("button", { name: "Fechar", exact: true }).filter({ hasText: "Fechar" }).click();

  // um arquivo que não é o relatório é recusado com a mensagem
  await page.getByTestId("repasses-importar").click();
  const janela3 = page.getByRole("dialog", { name: /Importar relatório de liberações/ });
  await janela3.getByTestId("repasses-importar-arquivo").setInputFiles({ name: "outro.csv", mimeType: "text/csv", buffer: Buffer.from("a;b\n1;2\n") });
  await janela3.getByTestId("repasses-importar-enviar").click();
  await expect(janela3.getByTestId("repasses-importar-erro")).toContainText("coluna");
  await janela3.getByRole("button", { name: "Cancelar" }).first().click();

  // ---- conciliar: a baixa do recebimento (60,00) com a tarifa (7,20) fecha com a entrada de 52,80 ----
  // recebimentos-51: com a conta da venda cobrando na maquininha, conciliar pede confirmação
  const aReceber = await get("/financeiro/contas-a-receber?per_page=50");
  expect(aReceber.items).toHaveLength(1);
  await cobrarNaMaquininha(request, h, aReceber.items[0].id);
  await linha.getByTestId("repasse-conciliar").click();
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await confirmarMaquininha(page);
  await expect(page.getByText("Repasse conciliado").first()).toBeVisible();
  await expect(linha).toContainText("Conciliado");
  await expect(linha.getByTestId("repasse-conciliar")).toHaveCount(0);
  await page.getByTestId("repasses-filtro-conciliado").click();
  await expect(linha).toHaveCount(1);
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // a baixa está no Financeiro: o valor cheio e a tarifa
  const extratos = await get("/financeiro/extratos");
  expect(extratos.items.length).toBeGreaterThan(0);
});
