import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { semEstouroEmTodas } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { hoje as hojeBrasilia, somarDias } from "./datas";

// LX-03 — Curva ABC com sobra (e selo «sem custo»), RFM por cliente com selo na ficha e «Quem deve comprar», nos perfis de toque e no desktop.

test("LX-03 sobra na curva ABC, RFM e selo na ficha do cliente", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("lx03", test.info());
    await cadastrarEmpresa(page, "Relatório RFM", email, { nome: "Admin LX03" });
    const api = await apiLogada(page.request, email, { verificarGet: true });
    const me = await api.get("/auth/me");
    const loja = me.loja_atual.id;
    const ana = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Ana LX03", documento: "52998224725" });
    const beto = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Beto LX03", documento: "11144477735" });
    // o preço do produto vem da tabela de preços (valor_venda só vale para serviço): sem ela o produto sem custo sairia a R$ 0,00
    const tabelaPreco = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    const arroz = await api.post("/produtos", { nome: "Arroz LX03", custo: "10,00", precos: [{ tabela_id: tabelaPreco, valor: "30.00" }], lojas: [{ loja_id: loja, atual: "50" }] });
    const brinde = await api.post("/produtos", { nome: "Brinde LX03", precos: [{ tabela_id: tabelaPreco, valor: "10.00" }], lojas: [{ loja_id: loja, atual: "50" }] });
    const situacoes = await api.get("/situacoes-pedido");
    const situacao = situacoes.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Concretizada");
    // data-real: o RFM e o ciclo de compra contam os dias até o «hoje» do servidor (relógio dele, Brasília); o preparo é relativo a ele, pela API
    const hoje = hojeBrasilia();
    // Caio compra a cada 20 dias e a última foi há 30: a próxima esperada passou há 10 dias.
    const caio = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Caio LX03", documento: "39053344705" });
    for (const n of [70, 50, 30]) await api.post("/vendas", { cliente_id: caio.id, data: somarDias(hoje, -n), situacao_id: situacao.id, itens: [{ item_id: arroz.id, quantidade: "1" }] });
    await api.post("/vendas", { cliente_id: ana.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: arroz.id, quantidade: "8" }] });
    await api.post("/vendas", { cliente_id: beto.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: brinde.id, quantidade: "2" }] });

    // Curva ABC: coluna Sobra e selo «sem custo» no produto sem custo; ordenar pela sobra
    await page.goto("/relatorios/vendas/curva-abc-produtos");
    const tabela = page.getByTestId("rel-tabela");
    await expect(tabela).toContainText("Arroz LX03");
    // no celular a tabela vira cartões, sem cabeçalho: a ordem vem do seletor «Ordenar por» (a janela decide, não o nome do perfil)
    const seletor = page.getByTestId("rel-ordenar");
    const emCartoes = await seletor.isVisible();
    if (emCartoes) await expect(seletor.getByRole("option", { name: "Margem (R$)" })).toHaveCount(1);
    else await expect(tabela.getByRole("columnheader", { name: /Margem \(R\$\)/ })).toBeVisible();
    await expect(tabela.getByTestId("rel-sem-custo")).toHaveText("sem custo");
    // Ordenar pela sobra: dois cliques dão as duas ordens, com o Arroz (sobra maior) e o Brinde em extremos opostos.
    const ordenaPelaSobra = async () => (emCartoes ? seletor.selectOption({ label: "Margem (R$)" }) : tabela.getByRole("columnheader", { name: /Margem \(R\$\)/ }).click());
    const inverte = async () => (emCartoes ? page.getByRole("button", { name: /Ordem (de)?crescente/ }).click() : tabela.getByRole("columnheader", { name: /Margem \(R\$\)/ }).click());
    await ordenaPelaSobra();
    await expect(tabela.locator("tbody tr")).toHaveCount(2);
    const primeiro = async () => (await tabela.locator("tbody tr").first().innerText()).includes("Arroz LX03") ? "arroz" : "brinde";
    // a ordenação vem do servidor e a tabela mostra as linhas antigas até ela chegar: espera cada ordem (crescente e depois decrescente) em vez de ler uma vez
    await expect.poll(primeiro).toBe("brinde");
    await inverte();
    await expect.poll(primeiro).toBe("arroz");

    // RFM: Ana e Beto com segmento (selo) e notas
    await page.goto("/relatorios/vendas/clientes-rfm");
    await expect(page.getByRole("heading", { name: "Clientes por RFM", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-tabela")).toContainText("Ana LX03");
    await expect(page.getByTestId("rel-tabela")).toContainText("Beto LX03");
    await expect(page.getByTestId("rel-selo-segmento").first()).toBeVisible();
    await page.goto("/relatorios/vendas/quem-deve-comprar");
    await expect(page.getByRole("heading", { name: "Quem deve comprar", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-tabela")).toContainText("Caio LX03");
    await expect(page.getByTestId("rel-selo-situacao").first()).toHaveText("Atrasado");

    // Ficha do cliente: selo do segmento
    await page.goto(`/cadastros/clientes/${ana.id}`);
    await expect(page.getByTestId("selo-rfm")).toBeVisible();

    // Sem estouro horizontal em nenhuma largura, nos dois temas
    for (const url of ["/relatorios/vendas/clientes-rfm", `/cadastros/clientes/${ana.id}`]) {
      await page.goto(url);
      await semEstouroEmTodas(page, { larguras: [1920, 1366, 820, 1180, 390, 360] });
    }
  } finally {
    await page.close();
  }
});
