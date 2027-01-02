import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { ateRevisar, continuar, escolherCliente } from "./helpers/pedido-passos";
import { escolherOpcaoToque } from "./helpers/campos";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abrirSecao } from "./helpers/pedido-celular";

// OE-22: promoções e cupons que aplicam o preço no pedido. A promoção é criada pela tela; o pedido mostra a origem do desconto, o
// cupom entra no passo do total e a venda gravada mostra os dois. Roda em todos os perfis (no toque as buscas abrem em folha).

test("promoção e cupom aplicam o preço no pedido", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const email = emailUnico("promo", info);
  await cadastrarEmpresa(page, "Mercado Promoção", email, { nome: "Admin Promoção" });
  const { get, post } = await apiLogada(page.request, email);
  const loja = (await get("/lojas"))[0].id;
  await post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: `cliente.${info.project.name}.${Date.now()}@nitrous.test` });
  await post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: loja, atual: "100" }] });
  await post("/cupons", { codigo: "OFERTA5", tipo: "valor", valor: "5,00" });

  // a promoção, pela tela de Itens › Promoções e cupons
  await page.goto("/itens/promocoes");
  await page.getByTestId("nova-promocao").click();
  await page.getByLabel("Nome", { exact: true }).fill("Semana do Arroz");
  await page.getByLabel("Vale para").selectOption("pedido");
  await page.getByLabel("Desconto (%)").fill("20");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await page.getByRole("button", { name: "Salvar promoção" }).click();
  await expect(page.getByText("Promoção salva").first()).toBeVisible();
  await expect(page.getByTestId("lista-promocoes").getByText("Semana do Arroz")).toBeVisible();
  await expect(page.getByTestId("lista-promocoes").getByText("20% de desconto")).toBeVisible();
  await verificaLayout(page, { minimo: touch ? 44 : 0 });

  // o cupom aparece na lista de cupons
  await page.getByRole("tab", { name: "Cupons" }).click();
  await expect(page.getByTestId("lista-cupons").getByText("OFERTA5")).toBeVisible();

  // o simulador «quanto fica»
  await page.getByRole("tab", { name: "Valor resultante" }).click();
  const nomeBusca = "Buscar produto por nome ou código";
  await escolherOpcaoToque(page, touch, nomeBusca, "Arroz", /Arroz 5 kg/);
  await expect(page.getByTestId("simulador-total")).toContainText("Valor final");
  await page.getByLabel("Cupom para simular").fill("OFERTA5");
  await expect(page.getByTestId("simulador-linhas")).toContainText("Promoção Semana do Arroz · 20%");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });

  // o pedido: a promoção entra sozinha, rateada na linha, com a origem
  await page.goto("/orcamentos/novo?completo=1");
  await escolherCliente(page, "Serra", /Mercado Serra/);
  await continuar(page);
  const busca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, touch, busca, "Arroz", /Arroz 5 kg/);
  await expect(page.getByTestId("promocao-origem")).toContainText("Promoção Semana do Arroz · 20%");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await continuar(page);
  // o cupom, no passo do total
  await page.getByLabel("Cupom de desconto").fill("OFERTA5");
  await expect(page.getByText("Cupom aplicado")).toBeVisible();
  await expect(page.getByTestId("desconto-promocional")).toBeVisible();
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Orçamento nº 1");
  await abrirSecao(page, info, "Pagamento"); // os descontos ficam na aba Pagamento da ficha
  await expect(page.getByTestId("ver-desconto-promocional")).toBeVisible();
  await expect(page.getByTestId("ver-cupom")).toContainText("5,00");
});

// UX-34: «Dias sem comprar» (público de marketing) é campo de inteiro, sem type="number": digitar «1», apagar e digitar «3» dá «3»
// (não «13» nem «0»), e o teclado do celular é o numérico.
test("público de marketing: dias sem comprar guarda o que foi digitado", async ({ page, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Mercado Dias", emailUnico("promo-dias", info), { nome: "Admin Dias" });
  await page.goto("/marketing/promocoes");
  await page.getByRole("combobox", { name: "Tipo de condição" }).selectOption("inativos");
  await page.getByRole("button", { name: "Adicionar condição" }).click();
  const dias = page.getByRole("textbox", { name: "Dias sem comprar" });
  await expect(dias).toHaveValue("60");
  await dias.fill("1");
  await dias.fill("");
  await expect(dias).toHaveValue("");
  await dias.pressSequentially("3");
  await expect(dias).toHaveValue("3");
  if (isMobile) await expect(dias).toHaveAttribute("inputmode", "numeric");
});
