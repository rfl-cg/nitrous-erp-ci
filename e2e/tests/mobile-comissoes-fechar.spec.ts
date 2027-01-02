import { expect, test } from "@playwright/test";
import { semRolagemLateral, LARGURAS_COMPLETAS, emTodasAsLarguras } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, apiLogada } from "./helpers/empresa";
import { hoje as hojeBR } from "./datas";
import { TEMPO } from "./helpers/tempos";

// COMIS-01 — fechar as comissões do período: prévia, uma conta a pagar por vendedor e desfazer. No computador e nos perfis de toque.

test("COMIS-01 fecha e desfaz o fechamento de comissões sem estourar a tela", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("comis01", test.info());
    await cadastrarEmpresa(page, "Comissões Fechar", email, { nome: "Admin Comis01" });
    const { cabecalho: headers, post } = await apiLogada(page.request, email);
    const me = await (await page.request.get("/v1/auth/me", { headers })).json();
    const loja = me.loja_atual.id;
    const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Comis01", documento: "52998224725" });
    const tabela = (await (await page.request.get("/v1/tabelas-preco", { headers })).json())[0].id as string; // produto: o preço vem da tabela (valor_venda só vale para serviço)
    const arroz = await post("/produtos", { nome: "Arroz Comis01", custo: "10,00", precos: [{ tabela_id: tabela, valor: "20" }], lojas: [{ loja_id: loja, atual: "20" }] });
    const situacoes = await (await page.request.get("/v1/situacoes-pedido", { headers })).json();
    const situacao = situacoes.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Concretizada");
    const vendedor = await post("/funcionarios", { nome: "Vendedor Comis01", lojas: [loja], comissao_pct: "10", comissao_liberacao: "integral", acesso: { permitir: false } });
    const hoje = hojeBR();
    await post("/vendas", { vendedor_id: vendedor.id, cliente_id: cliente.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: arroz.id, quantidade: "3" }] });

    // sem estouro lateral em nenhuma largura, nos dois temas (a tela de fechamento e a prévia)
    const semEstouro = async (rotulo: string) => {
      await emTodasAsLarguras(page, async ({ width, tema }) => {
        await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `${rotulo}: estouro horizontal em ${width}px / ${tema}` });
      }, { larguras: LARGURAS_COMPLETAS });
      await page.setViewportSize({ width: 1366, height: 900 });
    };

    await page.goto("/vendas/comissoes");
    await expect(page.getByTestId("comissoes-fechamentos")).toBeVisible();
    await page.getByTestId("comissoes-fechamentos").click();
    await expect(page.getByRole("heading", { name: "Fechamento de comissões" })).toBeVisible();
    await expect(page.getByText("Nenhum fechamento ainda")).toBeVisible();

    const viewport = page.viewportSize();
    const toque = test.info().project.use.isMobile ?? ((viewport?.width ?? 1280) < 1280);
    await page.getByRole("button", { name: "Este mês" }).click();
    const abrir = page.getByTestId("fechamento-abrir");
    if (toque) expect((await abrir.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(43);
    await abrir.click();
    const previa = page.getByTestId("fechamento-previa");
    await expect(previa).toContainText("Vendedor Comis01");
    await expect(page.getByTestId("previa-Vendedor Comis01")).toContainText("Gera conta a pagar");
    await expect(page.getByTestId("previa-Vendedor Comis01")).toContainText("6,00"); // 3 × 20 × 10%
    await semEstouro("prévia");

    const confirmar = page.getByTestId("fechamento-confirmar");
    if (toque) expect((await confirmar.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(43);
    await confirmar.click();
    await expect(page.getByText("1 conta a pagar gerada")).toBeVisible();
    const linha = page.getByTestId("fechamento-Vendedor Comis01");
    await expect(linha.first()).toContainText("6,00");
    await expect(linha.first()).toContainText("A pagar");
    await semEstouro("lista");

    // a mesma venda não entra de novo: na liberação integral ela fica de fora da prévia, com o aviso («Já fechado» é do «ao receber»)
    await abrir.click();
    await expect(page.getByTestId("previa-Vendedor Comis01")).toContainText("1 venda já fechada não foi incluída");
    await expect(page.getByTestId("previa-Vendedor Comis01")).toContainText("Nenhuma comissão a fechar");
    await expect(page.getByTestId("fechamento-confirmar")).toBeDisabled();
    await page.keyboard.press("Escape");

    // desfazer: a conta a pagar é cancelada e o fechamento sai da lista de ativos
    const desfazer = page.getByTestId("fechamento-desfazer").first();
    if (toque) expect((await desfazer.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(43);
    await desfazer.click();
    await page.getByRole("button", { name: "Desfazer fechamento" }).click();
    await expect(page.getByText("Fechamento desfeito")).toBeVisible();
    await expect(page.getByTestId("fechamento-Vendedor Comis01").first()).toContainText("Desfeito");
  } finally {
    await page.close();
  }
});
