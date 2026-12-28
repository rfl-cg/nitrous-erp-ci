import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CRM-G02: «Carteira e territórios» no computador, no tablet e no celular: região por cidade, cliente novo recebe o vendedor da região,
// fila «sem vendedor», transferência com prévia (leva a oportunidade e a meta) e histórico.
test("carteira: região, cliente novo com vendedor, transferência e histórico em todos os perfis", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const email = emailUnico("crmg02", info);
  await cadastrarEmpresa(page, "Carteira CRM-G02", email, { nome: "Admin CRMG02" });
  const api = await apiLogada(page.request, email);

  // ---- preparo (API): dois vendedores e um cliente fora de qualquer região ----
  const lojaId = (await api.get("/lojas"))[0].id as string;
  const vendedor = async (nome: string) => (await api.post("/funcionarios", { nome, lojas: [lojaId], acesso: { permitir: false } })).id as string;
  const ana = await vendedor("Ana Carteira");
  const bruno = await vendedor("Bruno Carteira");
  const endereco = (cidade: string, uf: string) => [{ principal: true, logradouro: "Rua Alfa", numero: "10", bairro: "Centro", cidade, uf, cep: "40000-000" }];
  const recife = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Recife Carteira", email: "recife@carteira.nitrous.test", enderecos: endereco("Recife", "PE") })).id as string;

  // ---- região «Salvador → Ana», pela tela ----
  await page.goto("/cadastros/carteira");
  await expect(page.getByTestId("carteira")).toBeVisible();
  await page.getByTestId("carteira-nova-regiao").click();
  await page.getByTestId("regiao-nome").fill("Salvador e entorno");
  await page.getByTestId("regiao-uf").selectOption("BA");
  await page.getByTestId("regiao-cidade").fill("Salvador");
  await page.getByTestId("regiao-vendedor").selectOption({ label: "Ana Carteira" });
  if (touch) await verificaLayout(page, { minimo: 44, navegacao: ".modal footer .btn, .modal select, .modal input" });
  await page.getByTestId("carteira-salvar-regiao").click();
  const regioes = page.getByTestId("carteira-regioes");
  await expect(regioes).toContainText("Salvador e entorno");
  await expect(regioes).toContainText("Ana Carteira");
  await semRolagemLateral(page);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.screenshot({ path: info.outputPath(`carteira-regioes-${tema}.png`) });
  }

  // ---- cliente novo em Salvador chega à Ana; o de Recife continua sem vendedor ----
  const salvador = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Salvador Carteira", email: "salvador@carteira.nitrous.test", enderecos: endereco("Salvador", "BA") })).id as string;
  expect((await api.get(`/clientes/${salvador}`)).vendedor_id).toBe(ana);
  expect((await api.get(`/clientes/${recife}`)).vendedor_id ?? null).toBeNull();

  await page.getByRole("tab", { name: "Sem vendedor" }).click();
  const fila = page.getByTestId("carteira-fila");
  await expect(fila).toContainText("Cliente Recife Carteira");
  await expect(fila).not.toContainText("Cliente Salvador Carteira");

  // ---- transferir a carteira da Ana para o Bruno: prévia e confirmação ----
  await page.getByRole("tab", { name: "Transferir carteira" }).click();
  await page.getByTestId("transf-de").selectOption({ label: "Ana Carteira" });
  await page.getByTestId("transf-para").selectOption({ label: "Bruno Carteira" });
  await page.getByTestId("transf-motivo").fill("Férias da Ana");
  await page.getByTestId("carteira-previa").click();
  await expect(page.getByTestId("carteira-previa-clientes")).toHaveText("1");
  await expect(page.getByTestId("carteira-previa-resultado")).toContainText("Cliente Salvador Carteira");
  if (touch) await verificaLayout(page, { minimo: 44, navegacao: ".carteira .btn, .carteira select, .carteira input" });
  await semRolagemLateral(page);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.screenshot({ path: info.outputPath(`carteira-transferir-${tema}.png`), fullPage: true });
  }
  await page.getByTestId("carteira-transferir-confirmar").click();
  await page.getByRole("button", { name: "Transferir", exact: true }).last().click();

  // ---- histórico: o lote aparece e o cliente mudou de dono ----
  const historico = page.getByTestId("carteira-historico");
  await expect(historico).toContainText("Ana Carteira");
  await expect(historico).toContainText("Bruno Carteira");
  await expect(historico).toContainText("Férias da Ana");
  expect((await api.get(`/clientes/${salvador}`)).vendedor_id).toBe(bruno);
  await historico.getByRole("button").first().click();
  await expect(page.getByTestId("carteira-lote-clientes")).toContainText("Cliente Salvador Carteira");
  if (touch) await verificaLayout(page, { minimo: 44, navegacao: ".modal footer .btn" });
  await page.screenshot({ path: info.outputPath("carteira-historico.png") });
});
