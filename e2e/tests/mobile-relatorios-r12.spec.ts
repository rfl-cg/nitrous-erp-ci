import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { fecharBusca } from "./helpers/relatorios";

test("R-12 gera orçamentos e devoluções sem rolagem lateral", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxo); // leva ~35 s sozinho; em CI carregada estourou os 60 s do celular-pequeno
  const page = await browser.newPage();
  try {
    const email = emailUnico("r12", test.info());
    await cadastrarEmpresa(page, "Relatórios R12", email, { nome: "Admin R12" });
    for (const [id, titulo] of [["devolucoes", "Devoluções"], ["produtos-devolvidos", "Produtos devolvidos"], ["orcamentos", "Orçamentos"]]) {
      await page.goto(`/relatorios/vendas/${id}`);
      await expect(page.getByRole("heading", { name: titulo, exact: true })).toBeVisible();
      await expect(page.getByText("Nenhum resultado para estes filtros", { exact: true })).toBeVisible();
      await page.getByTestId("rel-busca").click();
      await expect(page.getByTestId("filtro-situacao_id")).toBeVisible();
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
      await fecharBusca(page);
      // Sem resultados não há o que exportar.
      await expect(page.getByTestId("rel-exportar")).toBeDisabled();
    }
    const { get, post } = await apiLogada(page.request, email);
    const me = await get("/auth/me");
    const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente R12", documento: "52998224725" });
    const produto = await post("/produtos", { nome: "Produto R12", custo: "4", valor_venda: "10", lojas: [{ loja_id: me.loja_atual.id, atual: "20" }] });
    const hoje = hojeBR();
    await post("/orcamentos", { cliente_id: cliente.id, data: hoje, itens: [{ item_id: produto.id, quantidade: "10" }] });
    const situacoes = await get("/situacoes-pedido");
    const situacao = situacoes.find((s: { etapa: string; nome: string }) => s.etapa === "venda" && s.nome === "Concretizada");
    const venda = await post("/vendas", { cliente_id: cliente.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: produto.id, quantidade: "10" }] });
    await post("/devolucoes", { pedido_id: venda.id, tipo: "devolucao", destino: "vale", itens: [{ ordem: 1, quantidade: "2" }] });
    for (const [id, conteudo] of [["orcamentos", "Cliente R12"], ["devolucoes", "Cliente R12"], ["produtos-devolvidos", "Produto R12"]]) {
      await page.goto(`/relatorios/vendas/${id}`);
      await expect(page.getByTestId("rel-tabela")).toContainText(conteudo, { timeout: 30_000 }); // o relatório carrega do servidor; com a API carregada passa dos 10 s padrão
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
      await page.getByTestId("rel-exportar").click();
      const download = page.waitForEvent("download");
      await page.getByTestId("rel-exportar-csv").click();
      expect((await download).suggestedFilename()).toContain(`relatorio-${id}`);
    }
  } finally { await page.close(); }
});
