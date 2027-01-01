import { expect, test } from "@playwright/test";
import { fecharBusca } from "./helpers/relatorios";
import { semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// R-09 — Comissões no computador e nos perfis de toque.

test("R-09 gera comissões e exporta nos perfis desktop e toque", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  await page.addInitScript(() => {
    (window as unknown as { __impressoes: number }).__impressoes = 0;
    window.print = () => {
      (window as unknown as { __impressoes: number }).__impressoes++;
    };
  });
  try {
    const email = emailUnico("r09", test.info());
    await cadastrarEmpresa(page, "Relatório Itens", email, { nome: "Admin R09" });
    const { get, post } = await apiLogada(page.request, email);
    const me = await get("/auth/me");
    const loja = me.loja_atual.id;
    const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente R09", documento: "52998224725" });
    const arroz = await post("/produtos", { nome: "Arroz R09", custo: "10,00", valor_venda: "20", lojas: [{ loja_id: loja, atual: "20" }] });
    const servico = await post("/servicos", { nome: "Instalação R09", custo: "60", valor_venda: "100", lojas: [{ loja_id: loja }] });
    const situacoes = await get("/situacoes-pedido");
    const situacao = situacoes.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Concretizada");
    const vendedor = await post("/funcionarios", { nome: "Vendedor R09", lojas: [loja], comissao_pct: "10", comissao_liberacao: "integral", acesso: { permitir: false } });
    const hoje = hojeBR();
    await post("/vendas", { vendedor_id: vendedor.id, cliente_id: cliente.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: arroz.id, quantidade: "3" }, { item_id: servico.id, quantidade: "1" }] });
    await post("/vendas", { vendedor_id: vendedor.id, cliente_id: cliente.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: arroz.id, quantidade: "2" }] });

    for (const [grupo,id,titulo] of [["vendas","comissoes-produtos","Comissões por produto"],["vendas","comissoes-servicos","Comissões por serviço"],["financeiro","comissao-financeira","Comissão financeira"]]) {
      await page.goto(`/relatorios/${grupo}/${id}`);
      await expect(page.getByRole("heading",{name:titulo,exact:true})).toBeVisible();
      await expect(page.getByTestId("rel-tabela")).toContainText("Vendedor R09");
      await page.getByTestId("rel-busca").click();
      await expect(page.getByTestId("filtro-vendedor_id")).toContainText("Vendedor R09");
      await fecharBusca(page);
      await page.getByTestId("rel-exportar").click();
      const arquivo=page.waitForEvent("download");
      await page.getByTestId("rel-exportar-csv").click();
      expect((await arquivo).suggestedFilename()).toContain(`relatorio-${id}`);
    // Sem estouro horizontal em nenhuma largura, nos dois temas
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `Estouro horizontal em ${width}px / ${tema}` });
      await page.screenshot({ path: test.info().outputPath(`r09-${test.info().project.name}-${width}-${tema}.png`), fullPage: true });
    });
    }
  } finally {
    await page.close();
  }
});
