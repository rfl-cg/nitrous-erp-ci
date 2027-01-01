import { esperarFechamentoDasFolhas } from "./helpers/esperas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { perfil } from "./helpers/perfil";
import { aplicarTema, conferirAlturaDeToque, emTodasAsLarguras, semRolagemLateral, verificaLayout, verificaNaTela } from "./helpers/layout";
import { escolherOpcaoToque } from "./helpers/campos";
import { escolherCliente } from "./helpers/pedido-passos";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// ME-01: Melhor Envio. Conectar pela autorização no site (o Melhor Envio é o falso montado em /v1/teste/me), depois «Cotar frete» no
// formulário da venda: o CEP de entrega vem do cliente, o peso e as medidas do cadastro do produto, e escolher um serviço preenche o
// valor do frete. Nenhuma chamada real. Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco).

test("Melhor Envio: conectar na Central e cotar o frete na venda", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { toque, largura, larguras } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "me", empresa: "Melhor Envio E2E", nome: "Operador Frete", cnpj: "11222333000181", base: base }, info);

  // preparo por API: CEP da loja, um produto com peso e medidas e um cliente com endereço
  const lojas = (await api.get("/lojas")) as { id: string }[];
  const empresa = await api.get(`/lojas/${lojas[0].id}/empresa`);
  await api.put(`/lojas/${lojas[0].id}/empresa`, { ...empresa, cep: "01310-100" });
  await api.post("/produtos", { nome: "Caixa Frete ME", custo: "10,00", peso_bruto: "1,200", largura: "20", altura: "10", comprimento: "30", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Frete ME", enderecos: [{ cep: "20040-020", logradouro: "Rua da Quitanda", numero: "10", bairro: "Centro", cidade: "Rio de Janeiro", uf: "RJ", principal: true }] });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) sem conexão, a cotação explica o que fazer (e leva à Central)
  await page.goto("/vendas/novo?completo=1");
  await escolherCliente(page, "Cliente Frete ME");
  await page.getByTestId("passo-continuar").click();
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, toque, nomeBusca, "Caixa Frete ME", /Caixa Frete ME/);
  await page.getByRole("textbox", { name: "Valor de Caixa Frete ME", exact: true }).fill("80,00");

  await page.getByTestId("cotar-frete").click();
  const modal = page.getByRole("dialog", { name: "Cotar frete" });
  await expect(modal.getByTestId("frete-cep")).toHaveValue("20040-020"); // do endereço do cliente
  await modal.getByTestId("frete-calcular").click();
  await expect(modal.getByTestId("frete-erro")).toContainText("não está conectado");
  await expect(modal.getByRole("link", { name: "Abrir a Central de integrações" })).toBeVisible();
  const gaveta = page.getByRole("dialog", { name: /Integração Melhor Envio/ }).or(page.getByRole("complementary", { name: /Integração Melhor Envio/ }));
  await modal.getByRole("link", { name: "Abrir a Central de integrações" }).click();
  await page.getByRole("button", { name: "Sair sem salvar", exact: true }).click(); // ROB-21: a venda está suja; o link passa pelo «Sair sem salvar?»
  await expect(page).toHaveURL(/\/configuracoes\/integracoes\?app=me/);
  await expect(gaveta).toBeVisible();
  await expect(gaveta.getByRole("heading", { level: 2 })).toContainText("Melhor Envio");
  await expect(gaveta).toContainText("Disponível");
  await expect(gaveta.getByRole("tab", { name: "Visão geral" })).toHaveAttribute("aria-selected", "true");
  await expect(gaveta).toContainText("Conta Melhor Envio");
  await emTodasAsLarguras(
    page,
    async () => {
      await verificaLayout(page, {
        minimo: toque ? 44 : 0,
        formularios: toque,
        navegacao: ".top, .gv, .drawer-head .icon-btn, .int-corpo .tab, .int-acts .btn",
      });
      await verificaNaTela(gaveta, "gaveta do Melhor Envio");
    },
    { larguras, redimensionar: !toque },
  );
  await aplicarTema(page, "light");

  // 2) conectar pela autorização no site do Melhor Envio (falso): a Central já abriu com a gaveta do Melhor Envio (passo 1)
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await expect(gaveta.getByTestId("int-conectar")).toBeVisible();
  await expect(gaveta.getByText("aguardando credenciais", { exact: false })).toHaveCount(0);
  await gaveta.getByTestId("int-conectar").click();
  await expect(page).toHaveURL(/\/configuracoes\/integracoes/);
  await expect(page.getByText("Conta conectada.")).toBeVisible();
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await expect(gaveta).toContainText("Melhor Envio Loja");
  await expect(gaveta).not.toContainText("ME-ACC");
  await page.keyboard.press("Escape");

  // 3) a venda de novo: cotar e escolher o PAC preenche o frete
  await esperarFechamentoDasFolhas(page);
  await page.goto("/vendas/novo?completo=1");
  await escolherCliente(page, "Cliente Frete ME");
  await page.getByTestId("passo-continuar").click();
  await escolherOpcaoToque(page, toque, nomeBusca, "Caixa Frete ME", /Caixa Frete ME/);
  await page.getByRole("textbox", { name: "Valor de Caixa Frete ME", exact: true }).fill("80,00");
  await page.getByTestId("cotar-frete").click();
  await modal.getByTestId("frete-calcular").click();
  const opcoes = modal.getByTestId("frete-opcao");
  await expect(opcoes).toHaveCount(3);
  await expect(modal.getByTestId("frete-rota")).toContainText("01310-100");
  // 1,2 kg: PAC 18,90 + 5,40 = 24,30 (a menor); SEDEX 32,50 + 8,40 = 40,90
  await expect(opcoes.first()).toContainText("PAC");
  await expect(opcoes.first()).toContainText("24,30");
  await expect(opcoes.first()).toContainText("6 a 8 dias úteis");
  if (toque) {
    await semRolagemLateral(page);
    const caixa = await modal.getByRole("button", { name: /^Usar PAC/ }).boundingBox();
    conferirAlturaDeToque(caixa!.height);
    expect(caixa!.x + caixa!.width).toBeLessThanOrEqual(largura);
  }
  await modal.getByRole("button", { name: /^Usar PAC/ }).click();
  await expect(modal).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: "Valor do frete", exact: true })).toHaveValue("24,30");
});
