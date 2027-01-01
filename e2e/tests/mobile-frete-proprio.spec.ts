import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { perfil } from "./helpers/perfil";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { escolherOpcaoToque } from "./helpers/campos";
import { escolherCliente } from "./helpers/pedido-passos";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// FRT-02: frete próprio por regra. Cadastrar uma regra de faixa de CEP em Vendas › Opções auxiliares › Frete próprio (pela tela) e uma
// regra de bairro (por API), e «Cotar frete» na venda: a «Entrega própria» sai ao lado das transportadoras, vence a regra mais
// específica (bairro) e escolher preenche o valor do frete. O CEP é consultado no falso da API (Feira de Santana, bairro Centro); nada
// chama a rede. Roda no computador e nos perfis de toque (mobile-*.spec.ts); a asserção de toque usa isMobile/largura, nunca o nome do perfil.

test("Frete próprio: cadastrar regras e cotar na venda", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { toque, largura } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "fretep", empresa: "Frete Próprio E2E", nome: "Operador Frete", cnpj: "11222333000181", base: base }, info);

  // preparo por API: CEP da loja, um produto com peso e medidas, um cliente com endereço e a regra de bairro
  const lojas = (await api.get("/lojas")) as { id: string }[];
  const empresa = await api.get(`/lojas/${lojas[0].id}/empresa`);
  await api.put(`/lojas/${lojas[0].id}/empresa`, { ...empresa, cep: "01310-100" });
  await api.post("/produtos", { nome: "Caixa Frete Próprio", custo: "10,00", peso_bruto: "1,200", largura: "20", altura: "10", comprimento: "30", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Frete Próprio", enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "10", bairro: "Centro", cidade: "Feira de Santana", uf: "BA", principal: true }] });
  await api.post("/frete-regras", { nome: "Bairro Centro", tipo: "bairro", cidade_ibge: "2910800", bairro: "Centro", valor: "8,00", prazo_dias: 1 });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) a regra de faixa de CEP pela tela
  await page.goto("/vendas/auxiliares?aba=frete");
  await expect(page.getByText("Bairro Centro")).toBeVisible();
  await page.getByRole("button", { name: "Nova regra de frete" }).click();
  const form = page.getByRole("dialog", { name: "Frete próprio" });
  await form.getByLabel("Nome da regra").fill("Faixa de Feira");
  await form.getByLabel("CEP inicial").fill("44000000");
  await form.getByLabel("CEP final").fill("44999999");
  await form.getByLabel("Valor do frete").fill("12,50");
  await form.getByLabel("Prazo em dias úteis").fill("2");
  if (toque) {
    // os campos do formulário não estouram a janela nem rolam para o lado, e o botão de salvar tem alvo de 44 px
    await semRolagemLateral(page);
    // campos de 16 px no toque (sem zoom ao focar)
    for (const nome of ["Nome da regra", "CEP inicial", "Valor do frete", "Prazo em dias úteis"]) {
      expect(await form.getByLabel(nome).evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
    }
    const salvar = await form.getByRole("button", { name: "Salvar" }).boundingBox();
    conferirAlturaDeToque(salvar!.height);
    expect(salvar!.x + salvar!.width).toBeLessThanOrEqual(largura);
  }
  await form.getByRole("button", { name: "Salvar" }).click();
  await expect(page.getByText("Faixa de Feira")).toBeVisible();
  await expect(page.getByText("12,50").first()).toBeVisible();

  // 2) a venda: cotar traz a entrega própria; o bairro vence a faixa de CEP
  await page.goto("/vendas/novo?completo=1");
  await escolherCliente(page, "Cliente Frete Próprio");
  await page.getByTestId("passo-continuar").click();
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, toque, nomeBusca, "Caixa Frete Próprio", /Caixa Frete Próprio/);
  await page.getByRole("textbox", { name: "Valor de Caixa Frete Próprio", exact: true }).fill("80,00");

  await page.getByTestId("cotar-frete").click();
  const modal = page.getByRole("dialog", { name: "Cotar frete" });
  await expect(modal.getByTestId("frete-cep")).toHaveValue("44001-000");
  await expect(modal).toContainText("Cotação da entrega própria");
  await modal.getByTestId("frete-calcular").click();
  const opcoes = modal.getByTestId("frete-opcao");
  await expect(opcoes).toHaveCount(1);
  await expect(opcoes.first()).toContainText("Bairro Centro");
  await expect(opcoes.first()).toContainText("8,00");
  await expect(opcoes.first()).toContainText("1 dia útil");
  if (toque) {
    await semRolagemLateral(page);
    const caixa = await modal.getByRole("button", { name: /^Usar Bairro Centro/ }).boundingBox();
    conferirAlturaDeToque(caixa!.height);
    expect(caixa!.x + caixa!.width).toBeLessThanOrEqual(largura);
  }
  await modal.getByRole("button", { name: /^Usar Bairro Centro/ }).click();
  await expect(modal).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: "Valor do frete", exact: true })).toHaveValue("8,00");
});
