import { expect, test } from "@playwright/test";
import { semRolagemLateral, LARGURAS_COMPLETAS, emTodasAsLarguras } from "./helpers/layout";
import { hoje, somarDias } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { noCelular } from "./helpers/relatorios";

test("N-03 filtra, exporta e abre ações dos clientes inativos", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { baseURL, viewport, hasTouch, isMobile, deviceScaleFactor } = info.project.use;
  const page = await browser.newPage({ baseURL, viewport, hasTouch, isMobile, deviceScaleFactor });
  try {
    const email = emailUnico("inativos", info);
    await cadastrarEmpresa(page, "Indicadores N03", email, { nome: "Admin N03" });

    const { get, post } = await apiLogada(page.request, email);
    const me = await get("/auth/me");
    const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente N03", celular: "11999990000" });
    const servico = await post("/servicos", { nome: "Serviço N03", custo: "60", valor_venda: "100", lojas: [{ loja_id: me.loja_atual.id }] });
    const situacoes = await get("/situacoes-pedido");
    const concretizada = situacoes.find((s: { etapa: string; nome: string }) => s.etapa === "venda" && s.nome === "Concretizada");
    for (const dias of [100, 80]) {
      const data = somarDias(hoje(), -dias);
      await post("/vendas", { cliente_id: cliente.id, data, situacao_id: concretizada.id, itens: [{ item_id: servico.id, quantidade: "1" }] });
    }

    await page.goto("/relatorios/cadastros/clientes-inativos");
    await expect(page.getByRole("heading", { name: "Clientes inativos" })).toBeVisible();
    await expect(page.getByTestId("rel-cartoes")).toContainText("100%");
    await expect(page.getByTestId("rel-cartoes")).toContainText("400,00");
    await expect(page.getByTestId("rel-tabela")).toContainText("Cliente N03");
    await expect(page.getByRole("link", { name: "Abrir cliente" })).toHaveAttribute("href", `/cadastros/clientes/${cliente.id}`);
    await expect(page.getByRole("link", { name: "WhatsApp" })).toHaveAttribute("href", /^https:\/\/wa\.me\/5511999990000\?text=/);
    await page.getByRole("button", { name: "Exportar" }).click();
    const download = page.waitForEvent("download");
    await page.getByRole("button", { name: "CSV", exact: true }).click();
    expect((await download).suggestedFilename()).toContain("clientes-inativos");

    await page.getByRole("button", { name: "Personalizado" }).click();
    await page.getByRole("textbox", { name: "Dias sem comprar" }).fill("90");
    await page.getByRole("button", { name: "Gerar relatório" }).click();
    await expect(page.getByText("Nenhum cliente inativo", { exact: true })).toBeVisible();
    if (noCelular(page)) await page.getByTestId("rel-busca").click(); // «Gerar relatório» fecha a folha de filtros; «Limpar» fica nela
    await page.getByRole("button", { name: "Limpar", exact: true }).click();
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      await expect(page.getByTestId("rel-tabela")).toContainText("Cliente N03");
      await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `Estouro em ${width}px / ${tema}` });
      if (!hasTouch && (width === 1366 || width === 390)) {
        await page.screenshot({ path: info.outputPath(`inativos-${width}-${tema}.png`), fullPage: true });
      }
    }, { larguras: LARGURAS_COMPLETAS });
  } finally {
    await page.close();
  }
});
