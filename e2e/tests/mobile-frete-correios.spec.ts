import { esperarFechamentoDasFolhas } from "./helpers/esperas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { perfil } from "./helpers/perfil";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { escolherOpcaoToque } from "./helpers/campos";
import { escolherCliente } from "./helpers/pedido-passos";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-03a: Correios. Conectar pelo contrato (ID Correios, código de acesso, cartão de postagem) na Central, escolher os serviços
// cotados (PAC, SEDEX e um serviço do contrato) e «Cotar frete» na venda: os Correios são o falso montado em /v1/teste/correios, o
// preço sai do mais barato ao mais caro e escolher um serviço preenche o valor do frete. Nenhuma chamada real. Roda no computador e
// nos perfis de toque (o nome mobile-*.spec.ts liga os cinco); a asserção de toque usa isMobile/largura, nunca o nome do perfil.

test("Correios: conectar o contrato, escolher serviços e cotar o frete na venda", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { toque, largura } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "correios", empresa: "Correios E2E", nome: "Operador Correios", cnpj: "11222333000181", base: base }, info);

  // preparo por API: CEP da loja, um produto com peso e medidas e um cliente com endereço
  const lojas = (await api.get("/lojas")) as { id: string }[];
  const empresa = await api.get(`/lojas/${lojas[0].id}/empresa`);
  await api.put(`/lojas/${lojas[0].id}/empresa`, { ...empresa, cep: "01310-100" });
  await api.post("/produtos", { nome: "Caixa Frete Correios", custo: "10,00", peso_bruto: "1,200", largura: "20", altura: "10", comprimento: "30", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Frete Correios", enderecos: [{ cep: "20040-020", logradouro: "Rua da Quitanda", numero: "10", bairro: "Centro", cidade: "Rio de Janeiro", uf: "RJ", principal: true }] });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) conectar o contrato dos Correios na Central (chaves; o falso aceita e2e-correios / e2e-codigo-acesso / 0067599079)
  await page.goto("/configuracoes/integracoes?app=correios");
  const gaveta = page.getByRole("dialog", { name: /Integração Correios/ }).or(page.getByRole("complementary", { name: /Integração Correios/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await gaveta.getByTestId("int-conectar").click();
  await gaveta.getByLabel(/ID Correios/).fill("e2e-correios");
  await gaveta.getByLabel(/Código de acesso/).fill("e2e-codigo-acesso");
  await gaveta.getByLabel(/Cartão de postagem/).fill("0067599079");
  await gaveta.getByLabel(/Número do contrato/).fill("9912345678");
  await gaveta.getByLabel(/Diretoria regional/).fill("10");
  await gaveta.getByRole("button", { name: "Conectar", exact: true }).click();
  await expect(page.getByText("Conectada.")).toBeVisible();
  await expect(gaveta).not.toContainText("e2e-codigo-acesso");

  // 2) serviços: PAC e SEDEX já marcados; acrescenta um do contrato
  const servicos = gaveta.getByTestId("correios-servicos");
  await expect(servicos).toBeVisible();
  await servicos.getByTestId("correios-cod").fill("03050");
  await servicos.getByTestId("correios-nome").fill("Contrato Expresso");
  await servicos.getByTestId("correios-add").click();
  if (toque) {
    // no celular pequeno (360 px) o editor não rola para o lado e «Remover» tem alvo de 44 px
    await semRolagemLateral(page);
    const remover = await servicos.getByRole("button", { name: /^Remover Contrato Expresso/ }).boundingBox();
    conferirAlturaDeToque(remover!.height);
    expect(remover!.x + remover!.width).toBeLessThanOrEqual(largura);
    const caixaServ = await servicos.boundingBox();
    expect(caixaServ!.x + caixaServ!.width).toBeLessThanOrEqual(largura);
  }
  await servicos.getByTestId("correios-salvar").click();
  await expect(page.getByText("Serviços dos Correios salvos.")).toBeVisible();
  await page.keyboard.press("Escape");

  // 3) a venda: cotar e escolher o serviço do contrato preenche o frete
  await esperarFechamentoDasFolhas(page);
  await page.goto("/vendas/novo?completo=1");
  await escolherCliente(page, "Cliente Frete Correios");
  await page.getByTestId("passo-continuar").click();
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, toque, nomeBusca, "Caixa Frete Correios", /Caixa Frete Correios/);
  await page.getByRole("textbox", { name: "Valor de Caixa Frete Correios", exact: true }).fill("80,00");

  await page.getByTestId("cotar-frete").click();
  const modal = page.getByRole("dialog", { name: "Cotar frete" });
  await expect(modal.getByTestId("frete-cep")).toHaveValue("20040-020");
  await expect(modal).toContainText("Cotação dos Correios"); // só os Correios conectados
  await modal.getByTestId("frete-calcular").click();
  const opcoes = modal.getByTestId("frete-opcao");
  await expect(opcoes).toHaveCount(3);
  await expect(modal.getByTestId("frete-avisos")).toHaveCount(0);
  // 1,2 kg: PAC 16,40 + 3,84 = 20,24 (5 dias); contrato 21,00 + 4,80 = 25,80 (4 dias); SEDEX 29,80 + 7,32 = 37,12 (2 dias)
  await expect(opcoes.nth(0)).toContainText("PAC");
  await expect(opcoes.nth(0)).toContainText("20,24");
  await expect(opcoes.nth(0)).toContainText("5 dias úteis");
  await expect(opcoes.nth(1)).toContainText("Contrato Expresso");
  await expect(opcoes.nth(1)).toContainText("25,80");
  await expect(opcoes.nth(2)).toContainText("SEDEX");
  await expect(opcoes.nth(2)).toContainText("37,12");
  if (toque) {
    await semRolagemLateral(page);
    const caixa = await modal.getByRole("button", { name: /^Usar Contrato Expresso/ }).boundingBox();
    conferirAlturaDeToque(caixa!.height);
    expect(caixa!.x + caixa!.width).toBeLessThanOrEqual(largura);
  }
  await modal.getByRole("button", { name: /^Usar Contrato Expresso/ }).click();
  await expect(modal).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: "Valor do frete", exact: true })).toHaveValue("25,80");
});
