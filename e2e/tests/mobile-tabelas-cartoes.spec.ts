import { expect, test, type Locator, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { conferirAlturaDeToque, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { CNPJ_LOJA, configFiscal, xmlNFSe } from "./helpers/nfse";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { TEMPO } from "./helpers/tempos";
import { abrirSecao } from "./helpers/pedido-celular";

// MOB-10: tabelas largas viram cartão no celular (`cartoes-cel`, cada célula com o rótulo da coluna) e a prévia da planilha
// rola dentro do próprio quadro, com a primeira coluna fixa. Tablet e computador seguem como eram. Sem rolagem lateral da página.


const ui = (page: Page) => page.evaluate(() => document.documentElement.dataset.ui ?? "");

/** No celular a linha é um cartão: cabeçalho escondido e cada célula (menos a primeira) mostra o rótulo da coluna; fora dele a tabela é a de sempre. */
async function conferePerfil(page: Page, linha: Locator, rotulos: string[]) {
  const tabela = linha.locator("xpath=ancestor::table");
  const celular = (await ui(page)) === "celular";
  if (!celular) {
    await expect(tabela.locator("thead")).toBeVisible();
    return;
  }
  await expect(tabela.locator("thead")).toBeHidden();
  const lidos = await linha.locator("td[data-label]").evaluateAll((tds) =>
    tds.map((td) => ({ rotulo: td.getAttribute("data-label"), antes: getComputedStyle(td, "::before").content, primeira: td === td.parentElement!.firstElementChild, w: (td as HTMLElement).getBoundingClientRect().width })),
  );
  expect(lidos.map((l) => l.rotulo)).toEqual(rotulos);
  for (const l of lidos) {
    if (!l.primeira) expect(l.antes, `rótulo de ${l.rotulo}`).toBe(`"${l.rotulo}"`);
    expect(l.w).toBeGreaterThan(0);
  }
  // ações alcançáveis sem passar o mouse e com alvo de 44 px
  for (const b of await linha.locator(".icon-btn").all()) {
    const caixa = await b.boundingBox();
    conferirAlturaDeToque(caixa!.width, "alvo de toque");
    conferirAlturaDeToque(caixa!.height, "alvo de toque");
  }
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
}

test("tabelas largas viram cartão no celular: notas de compras, atividades de serviço, conta da venda e prévia da importação", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("mob10", info);
  await cadastrarEmpresa(page, "Cartoes MOB10", email, { nome: "Admin Mob10" });
  const api = await apiLogada(page.request, email, { verificarGet: true });
  await api.put("/fiscal/config", configFiscal("Cartoes MOB10 Ltda", "Cartoes MOB10"));

  // ---- Notas de compras (NFS-e tomada importada por XML) ----
  const tomada = xmlNFSe("22333444000181", "Beta Consultoria Ltda", CNPJ_LOJA, "Cartoes MOB10 Ltda", 9101, 21, "300.00");
  await page.clock.setFixedTime(MEIO_DIA_FISCAL); // a lista abre no mês do XML
  await page.goto("/fiscal/notas-compras");
  await page.getByTestId("importar-compras").click();
  await page.getByTestId("importar-nfse-compras").click();
  await page.getByTestId("arquivos-nfse").setInputFiles([{ name: "tomada.xml", mimeType: "text/xml", buffer: Buffer.from(tomada) }]);
  await expect(page.getByTestId("resultado-importacao")).toContainText("1 importado,");
  await page.getByTestId("fechar-importar-nfse").click();
  const nota = page.getByTestId("linha-nota-compra");
  await expect(nota).toHaveCount(1);
  // no celular a nota de compra é uma linha da lista, não uma linha de tabela: a data vai no título do dia, o resto na linha
  if ((await ui(page)) === "celular") {
    await expect(page.getByRole("list", { name: /: Hoje$/ }).getByTestId("linha-nota-compra")).toHaveCount(1); // o relógio está no dia da nota
    await expect(nota).toContainText("nº 9101 · NFS-e");
    await expect(nota).toContainText("R$ 300,00");
    await expect(nota).toContainText("Recebida");
  } else await conferePerfil(page, nota, ["Chave / Número", "Data", "Fornecedor", "Compra", "Tipo", "Situação", "Valor total"]);
  await expect(nota).toContainText("Beta Consultoria Ltda");
  if (info.project.use.hasTouch) await verificaLayout(page, { minimo: 44 });

  // ---- Atividades de serviço ----
  await api.post("/fiscal/nfse/atividades", { nome: "Instalação de redes MOB10", codigo_tributacao: "010101", codigo_municipal: "", nbs: "", cnae: "", descricao: "Cabeamento", aliquota_iss: "5.00", ativa: true });
  await page.goto("/fiscal/nfse/atividades");
  const atividade = page.getByTestId("linha-atividade");
  await expect(atividade).toHaveCount(1);
  // no celular a atividade é uma linha da lista: o código, o ISS e a situação ficam nela, e tocar abre a edição
  if ((await ui(page)) === "celular") {
    await expect(atividade).toContainText("Instalação de redes MOB10");
    await expect(atividade).toContainText("Cód. 010101");
    await expect(atividade).toContainText("ISS 5,00%");
    await expect(atividade).toContainText("Ativa");
    const alvo = atividade.getByRole("button");
    await expect(alvo).toHaveAttribute("aria-haspopup", "dialog");
    conferirAlturaDeToque((await alvo.boundingBox())!.height, "alvo de toque");
    await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  } else await conferePerfil(page, atividade, ["Atividade", "Cód. tributação", "Cód. municipal", "NBS", "CNAE", "ISS %", "Situação"]);
  await expect(atividade).toContainText("5,00");

  // ---- Conta da venda ----
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente MOB10", documento: "52998224725" });
  const me = await api.get("/auth/me");
  const servico = await api.post("/servicos", { nome: "Serviço MOB10", custo: "60", valor_venda: "100", lojas: [{ loja_id: me.loja_atual.id }] });
  const situacoes = await api.get("/situacoes-pedido");
  const situacao = situacoes.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Concretizada");
  const venda = await api.post("/vendas", { cliente_id: cliente.id, data: DIA_FISCAL, situacao_id: situacao.id, itens: [{ item_id: servico.id, quantidade: "1" }] });
  await page.goto(`/vendas/${venda.id}`);
  await abrirSecao(page, info, "Conta da venda");
  const conta = page.getByTestId("conta-itens").locator("tbody tr");
  await expect(conta).toHaveCount(1);
  await conferePerfil(page, conta, ["Item", "Receita", "Custo", "Impostos", "Comissão", "Taxas", "Margem", "Preço mínimo unitário"]);
  await expect(conta).toContainText("R$ 100,00");

  // ---- Prévia da importação de cadastros: rola dentro do quadro, 1ª coluna fixa ----
  await page.goto("/cadastros/clientes/importar");
  const csv = "Nome;CPF/CNPJ;E-mail;Cidade;UF\nPadaria Mob10;23.033.425/0001-00;pad@nitrous.test;Feira de Santana;BA\nCPF ruim;111.111.111-11;;;\n";
  await page.getByTestId("arquivo-importacao").setInputFiles({ name: "clientes.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
  await page.getByTestId("conferir").click();
  const previa = page.getByTestId("previa-planilha");
  await expect(previa).toBeVisible();
  await expect(previa.locator("tbody tr")).toHaveCount(2);
  await expect(previa.locator("thead")).toBeVisible(); // continua tabela (conferência lado a lado), nunca cartão
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  if ((await ui(page)) === "celular") {
    const primeira = previa.locator("tbody tr").first().locator("td").first();
    expect(await primeira.evaluate((el) => getComputedStyle(el).position)).toBe("sticky");
    const quadro = page.locator(".table-wrap:has([data-testid=previa-planilha])");
    const rola = await quadro.evaluate((el) => el.scrollWidth > el.clientWidth);
    if (rola) {
      await quadro.evaluate((el) => { el.scrollLeft = el.scrollWidth; });
      const caixa = await primeira.boundingBox();
      const quadroCaixa = await quadro.boundingBox();
      expect(Math.abs(caixa!.x - quadroCaixa!.x), "1ª coluna fica à esquerda do quadro").toBeLessThan(4);
    }
    await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  }
});
