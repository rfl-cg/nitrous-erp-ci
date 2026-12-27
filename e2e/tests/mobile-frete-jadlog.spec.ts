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

// CON-03b: Jadlog. Conectar pelo contrato (token, CNPJ, conta e contrato) na Central, escolher as modalidades
// cotadas (.Package, Expresso e Rodoviário) e «Cotar frete» na venda: a Jadlog é o falso montado em /v1/teste/jadlog, o
// preço sai do mais barato ao mais caro e escolher um serviço preenche o valor do frete. Nenhuma chamada real. Roda no computador e
// nos perfis de toque (o nome mobile-*.spec.ts liga os cinco); a asserção de toque usa isMobile/largura, nunca o nome do perfil.

test("Jadlog: conectar o contrato, escolher modalidades e cotar o frete na venda", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { toque, largura } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "jadlog", empresa: "Jadlog E2E", nome: "Operador Jadlog", cnpj: "11222333000181", base: base }, info);

  // preparo por API: CEP da loja, um produto com peso e medidas e um cliente com endereço
  const lojas = (await api.get("/lojas")) as { id: string }[];
  const empresa = await api.get(`/lojas/${lojas[0].id}/empresa`);
  await api.put(`/lojas/${lojas[0].id}/empresa`, { ...empresa, cep: "01310-100" });
  await api.post("/produtos", { nome: "Caixa Frete Jadlog", custo: "10,00", peso_bruto: "1,200", largura: "20", altura: "10", comprimento: "30", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Frete Jadlog", enderecos: [{ cep: "20040-020", logradouro: "Rua da Quitanda", numero: "10", bairro: "Centro", cidade: "Rio de Janeiro", uf: "RJ", principal: true }] });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) conectar o contrato da Jadlog na Central (chaves; o falso aceita o token e2e-jadlog-token e o CNPJ 11222333000181)
  await page.goto("/configuracoes/integracoes?app=jadlog");
  const gaveta = page.getByRole("dialog", { name: /Integração Jadlog/ }).or(page.getByRole("complementary", { name: /Integração Jadlog/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await gaveta.getByTestId("int-conectar").click();
  await gaveta.getByLabel(/Token da API/).fill("e2e-jadlog-token");
  await gaveta.getByLabel(/CNPJ do contratante/).fill("11222333000181");
  await gaveta.getByLabel(/Conta corrente/).fill("123456");
  await gaveta.getByLabel(/Número do contrato/).fill("123");
  await gaveta.getByRole("button", { name: "Conectar", exact: true }).click();
  await expect(page.getByText("Conectada.")).toBeVisible();
  await expect(gaveta).not.toContainText("e2e-jadlog-token");

  // 2) modalidades: .Package e Expresso já marcadas; acrescenta o Rodoviário
  const mods = gaveta.getByTestId("jadlog-servicos");
  await expect(mods).toBeVisible();
  await mods.getByRole("checkbox", { name: /Rodoviário/ }).check();
  if (toque) {
    // no celular pequeno (360 px) o editor não rola para o lado e as caixas têm alvo de 44 px
    await semRolagemLateral(page);
    const caixaMods = await mods.boundingBox();
    expect(caixaMods!.x + caixaMods!.width).toBeLessThanOrEqual(largura);
    const marca = await mods.locator("label.ck").first().boundingBox();
    conferirAlturaDeToque(marca!.height);
  }
  await mods.getByTestId("jadlog-salvar").click();
  await expect(page.getByText("Modalidades da Jadlog salvas.")).toBeVisible();

  // 2b) trocar as credenciais sem desconectar: a recusa mantém as atuais; o opcional em branco continua o guardado
  const trocar = gaveta.getByTestId("int-trocar-credenciais");
  if (toque) conferirAlturaDeToque((await trocar.boundingBox())!.height);
  await trocar.click();
  await expect(gaveta.getByLabel(/Token da API/)).toHaveValue(""); // o guardado nunca vem para a tela
  await gaveta.getByLabel(/Token da API/).fill("token-errado");
  await gaveta.getByLabel(/CNPJ do contratante/).fill("11222333000181");
  await gaveta.getByRole("button", { name: "Testar e alterar" }).click();
  await expect(page.getByText(/O serviço recusou as chaves/)).toBeVisible();
  await gaveta.getByLabel(/Token da API/).fill("e2e-jadlog-token");
  await gaveta.getByRole("button", { name: "Testar e alterar" }).click();
  await expect(page.getByText("Credenciais alteradas.")).toBeVisible();
  await expect(gaveta.getByRole("list", { name: "Conexões" })).toContainText("Conectada");
  await semRolagemLateral(page);
  await page.keyboard.press("Escape");

  // 3) a venda: cotar e escolher o serviço do contrato preenche o frete
  await esperarFechamentoDasFolhas(page);
  await page.goto("/vendas/novo?completo=1");
  await escolherCliente(page, "Cliente Frete Jadlog");
  await page.getByTestId("passo-continuar").click();
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, toque, nomeBusca, "Caixa Frete Jadlog", /Caixa Frete Jadlog/);
  await page.getByRole("textbox", { name: "Valor de Caixa Frete Jadlog", exact: true }).fill("80,00");

  await page.getByTestId("cotar-frete").click();
  const modal = page.getByRole("dialog", { name: "Cotar frete" });
  await expect(modal.getByTestId("frete-cep")).toHaveValue("20040-020");
  await expect(modal).toContainText("Cotação da Jadlog"); // só a Jadlog conectada
  await modal.getByTestId("frete-calcular").click();
  const opcoes = modal.getByTestId("frete-opcao");
  await expect(opcoes).toHaveCount(3);
  await expect(modal.getByTestId("frete-avisos")).toHaveCount(0);
  // 1,2 kg (a cubagem dá 1,0): .Package 12,00 + 3,00 = 15,00 (5 dias); Rodoviário 15,00 + 2,16 = 17,16 (6 dias); Expresso 25,00 + 6,00 = 31,00 (2 dias)
  await expect(opcoes.nth(0)).toContainText(".Package");
  await expect(opcoes.nth(0)).toContainText("15,00");
  await expect(opcoes.nth(0)).toContainText("5 dias úteis");
  await expect(opcoes.nth(1)).toContainText("Rodoviário");
  await expect(opcoes.nth(1)).toContainText("17,16");
  await expect(opcoes.nth(2)).toContainText("Expresso");
  await expect(opcoes.nth(2)).toContainText("31,00");
  if (toque) {
    await semRolagemLateral(page);
    const caixa = await modal.getByRole("button", { name: /^Usar Rodoviário/ }).boundingBox();
    conferirAlturaDeToque(caixa!.height);
    expect(caixa!.x + caixa!.width).toBeLessThanOrEqual(largura);
  }
  await modal.getByRole("button", { name: /^Usar Rodoviário/ }).click();
  await expect(modal).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: "Valor do frete", exact: true })).toHaveValue("17,16");
});
