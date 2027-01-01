import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// REC-02: tolerância de recebimento. Configurar o percentual, ver o máximo aceito na tela de receber, receber um pouco a mais do que o
// pedido e ser recusado acima da tolerância. Roda no computador e em todos os perfis de toque.

test("tolerância de recebimento: configura, mostra o máximo, aceita 102 de 100 e recusa 103", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "tol", empresa: "Tolerância E2E", nome: "Dono Tolerância", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const p = await post("/produtos", { nome: "Caneta tolerante", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "5" }] });
  const caneta = p.id as string;
  const f = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Papelaria Tolerante", razao_social: "Papelaria Tolerante Ltda", documento: "04221987000125", email: "tol@nitrous.test" });
  const forn = f.id as string;
  const sits = await get("/situacoes-compra");
  await post("/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), situacao_id: sits[0].id, itens: [{ item_id: caneta, quantidade: "100", custo_unit: "5,00" }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // configuração: o campo existe, começa vazio (0) e valida o percentual
  // no celular as seções das configurações são pílulas; no computador e no tablet, abas
  const abrirConfiguracoes = () =>
    perfil(info).celular
      ? page.getByRole("group", { name: "Seções de configurações" }).getByRole("button", { name: "Configurações", exact: true }).click()
      : page.getByRole("tab", { name: "Configurações", exact: true }).click();
  await page.goto("/estoque/auxiliares");
  await abrirConfiguracoes();
  const campo = page.getByLabel("Tolerância de recebimento em percentual");
  await expect(campo).toHaveValue("");
  await campo.fill("2");
  await page.getByTestId("salvar-config").click();
  await expect(page.getByText("Configurações salvas")).toBeVisible();
  await page.reload();
  await abrirConfiguracoes();
  await expect(page.getByLabel("Tolerância de recebimento em percentual")).toHaveValue("2");

  // recebimento: a linha mostra o máximo aceito
  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("linha-compra").first().click();
  await page.getByTestId("receber-compra").click();
  const modal = page.getByRole("dialog", { name: /Receber mercadoria/ });
  await expect(modal).toContainText("aceita até 102");
  await expect(modal).toContainText("tolerância de 2 %");
  if (info.project.use.isMobile) {
    const largura = await modal.evaluate((el) => ({ sw: el.scrollWidth, cw: el.clientWidth }));
    expect(largura.sw).toBeLessThanOrEqual(largura.cw + 1);
  }

  // acima da tolerância: recusado, estoque intacto
  const celular = perfil(info).celular;
  const enviarRecebimento = async () => {
    if (celular) {
      await page.getByTestId("conferir-itens").click();
      await expect(page.getByTestId("confirmar-recebimento")).not.toHaveAttribute("aria-disabled", "true");
    }
    await page.getByTestId("confirmar-recebimento").click();
  };
  await page.getByLabel("Quantidade recebida de Caneta tolerante").fill("103");
  await enviarRecebimento();
  await expect(modal).toContainText("é possível receber no máximo 102");
  expect(Number((await get(`/produtos/${caneta}`)).lojas[0].atual)).toBe(5);

  // dentro da tolerância: entra no estoque
  await page.getByLabel("Quantidade recebida de Caneta tolerante").fill("102");
  await enviarRecebimento();
  await expect(page.getByTestId("recebimento-feito")).toContainText("Recebimento nº 1 registrado");
  await page.getByTestId("recebimento-fechar").click();
  expect(Number((await get(`/produtos/${caneta}`)).lojas[0].atual)).toBe(107);
  await expect(page.getByTestId("recebimentos-da-compra")).toContainText("102");
});
