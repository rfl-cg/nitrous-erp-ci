import { expect, test, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { aplicarTema } from "./helpers/layout";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { respostaProblema } from "./helpers/falhar-rota";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// TEMPORÁRIO (CEL-04): capturas das telas do celular. Reprova de propósito no fim para o espelho guardar o relatório.
test("fotos", async ({ page, context }, info) => {
  test.setTimeout(TEMPO.fluxoLongo * 2);
  const email = emailUnico("cel04ft", info);
  await cadastrarEmpresa(page, "Fotos CEL04", email, { nome: "Admin Fotos" });
  test.skip(!(await ehCelular(page)), "só celular");
  const api = await apiLogada(page.request, email);
  const { post } = api;
  const largura = page.viewportSize()!.width;
  const foto = async (nome: string, inteira = false) => {
    await semEsqueleto(page);
    await assentar(page);
    await info.attach(`${largura}-${nome}.png`, { body: await page.screenshot({ fullPage: inteira }), contentType: "image/png" });
  };
  const duas = async (nome: string) => {
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await foto(`${nome}-${tema === "light" ? "claro" : "escuro"}`);
    }
    await aplicarTema(page, "light");
  };
  const dobro = () =>
    page.evaluate(() => {
      const m = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
      for (const [el, px] of m) el.style.fontSize = `${px * 2}px`;
    });

  await page.goto("/cadastros/clientes");
  await page.getByTestId("lista-celular").waitFor();
  await duas("01-lista-vazia");

  const end = [{ principal: true, logradouro: "Rua Professora Maria das Acácias de Albuquerque Vasconcelos", numero: "12000", bairro: "Parque Residencial das Laranjeiras", cidade: "Vitória", uf: "ES" }];
  const ana = await post("/clientes", { tipo_pessoa: "PJ", nome: "Comercial de Alimentos e Bebidas Nossa Senhora da Penha do Espírito Santo Ltda", documento: "11444777000161", celular: "27999991234", limite_credito: "1234567.89", enderecos: end });
  for (const [nome, documento] of [["Bruno Sá", "12345678909"], ["Carla Dias", "52998224725"], ["Zé", ""], ["123 Comércio", ""]]) await post("/clientes", { tipo_pessoa: "PF", nome, ...(documento ? { documento } : {}) });
  await post("/fornecedores", { tipo_pessoa: "PF", nome: "Distribuidora Norte", documento: "52998224725" });
  const plano = await planoDeContas(api, "receita");
  const forma = await formaDePagamento(api, "dinheiro");
  const conta = await contaBancaria(api);
  await post("/financeiro/contas-a-receber", { descricao: "Venda a prazo", competencia: "2026-01-10", vencimento: "2026-01-10", valor: "1.234.567,89", pessoa_id: ana.id, plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta }); // data-real: precisa estar vencida

  await page.goto("/cadastros/clientes");
  await expect(page.getByRole("link", { name: /Bruno/ })).toBeVisible();
  await duas("02-lista");
  await dobro();
  await foto("03-lista-texto200");
  await page.goto("/cadastros/clientes");
  await page.getByRole("searchbox").fill("bruno");
  await expect(page.getByRole("link", { name: /Carla Dias/ })).toHaveCount(0);
  await expect(page.getByRole("link", { name: /Bruno/ })).toBeVisible();
  await foto("04-lista-busca");
  await page.getByRole("searchbox").fill("nada disso aqui");
  await expect(page.getByText("Nenhum resultado com esses filtros")).toBeVisible();
  await foto("05-lista-sem-resultado");
  await page.getByRole("searchbox").fill("");
  await page.getByRole("button", { name: "Mais ações" }).click();
  await foto("06-lista-mais-acoes");

  await page.goto("/cadastros/fornecedores");
  await expect(page.getByRole("link", { name: /Distribuidora Norte/ })).toBeVisible();
  await foto("07-fornecedores");

  await page.goto(`/cadastros/clientes/${ana.id}`);
  await expect(page.getByRole("heading", { name: "Situação financeira" })).toBeVisible();
  await duas("08-ficha");
  await foto("09-ficha-inteira", true);
  await dobro();
  await foto("10-ficha-texto200");

  await page.goto(`/cadastros/clientes/${ana.id}/editar`);
  await expect(page.getByRole("button", { name: "Salvar cliente" })).toBeVisible();
  await duas("11-editar");
  await page.getByRole("tab", { name: "Endereços" }).click();
  await foto("12-editar-enderecos");
  await dobro();
  await foto("13-editar-texto200");

  await page.goto("/cadastros/clientes/novo");
  await expect(page.getByText("Etapa 1 de 3")).toBeVisible();
  await duas("14-novo-etapa1");
  await page.getByTestId("etapa-documento").fill("52998224725");
  await expect(page.getByTestId("etapa-duplicado")).toBeVisible();
  await foto("15-novo-duplicado");
  await page.getByRole("button", { name: "Usar outro documento" }).click();
  await page.getByRole("button", { name: "Continuar sem documento" }).click();
  await page.getByRole("button", { name: "Continuar", exact: true }).click();
  await duas("16-novo-etapa2");
  await page.getByTestId("nome").fill("Cliente de Teste das Capturas");
  await page.getByRole("button", { name: "Continuar", exact: true }).click();
  await duas("17-novo-etapa3");

  await page.route("**/v1/clientes/letras**", (r) => r.fulfill(respostaProblema(500, "Erro")));
  await page.goto("/cadastros/clientes");
  await expect(page.getByText(/Não foi possível/).first()).toBeVisible({ timeout: 30_000 });
  await foto("18-lista-erro");
  await page.unroute("**/v1/clientes/letras**");

  await page.goto("/campo");
  await expect(page.getByTestId("campo-catalogo")).toBeVisible();
  await page.goto("/campo/clientes");
  await expect(page.getByRole("link", { name: /Bruno/ })).toBeVisible();
  await context.setOffline(true);
  await expect(page.getByText(/clientes salvos neste aparelho/)).toBeVisible();
  await duas("19-sem-sinal");
  await context.setOffline(false);
  expect("capturas", "reprovação proposital para guardar o relatório").toBe("");
});
