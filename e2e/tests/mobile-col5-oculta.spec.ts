import { hoje } from "./datas";
import { expect, test } from "@playwright/test";
import { emailUnico, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { TEMPO } from "./helpers/tempos";

// UI-08: a 5ª coluna some até 760 px só onde a célula leva `.col5-oculta-cel` (antes: regra geral por posição).
// Em cada lista: a classe está só na 5ª célula da linha; some até 760 px e aparece acima disso.

const LISTAS = ["/vendas", "/orcamentos", "/cadastros/clientes", "/cadastros/fornecedores", "/itens/produtos", "/financeiro/contas-a-receber", "/financeiro/contas-a-pagar", "/estoque/movimentacoes", "/fiscal/nfe"];

test("5ª coluna: classe explícita esconde só a 5ª célula e só até 760 px", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("col5", info);
  await cadastrarEmpresa(page, "Mercado Col5", email, { nome: "Admin Col5" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cli = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PJ", nome: "Mercado Col5", razao_social: "Comercial Col5 Ltda", email: emailUnico("cliente", info) } });
  expect(cli.ok(), await cli.text()).toBeTruthy();
  // um fornecedor: a lista de fornecedores tem tabela mesmo vazia, e a conferência do alinhamento precisa de uma linha
  const forn = await page.request.post("/v1/fornecedores", { headers, data: { tipo_pessoa: "PJ", nome: "Distribuidora Col5" } });
  expect(forn.ok(), await forn.text()).toBeTruthy();
  const lojaId = (await (await page.request.get("/v1/lojas", { headers })).json())[0].id as string;
  const prod = await page.request.post("/v1/produtos", { headers, data: { nome: "Feijão 1 kg", custo: "5,00", lojas: [{ loja_id: lojaId, atual: "10" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  const venda = await page.request.post("/v1/vendas", { headers, data: { cliente_id: (await cli.json()).id, data: hoje(), itens: [{ item_id: (await prod.json()).id, quantidade: "1" }] } });
  expect(venda.ok(), await venda.text()).toBeTruthy();

  // a regra é de largura (≤ 760 px): o tablet de 1180 px (isMobile) mostra a 5ª coluna
  const celular = (page.viewportSize()?.width ?? 1200) <= 760;
  let comTabela = 0;
  for (const rota of LISTAS) {
    await page.goto(rota);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await semEsqueleto(page);
    await assentar(page);
    const marcadas = page.locator("th.col5-oculta-cel, td.col5-oculta-cel");
    const n = await marcadas.count();
    if (n === 0) continue; // lista vazia ou sem tabela
    comTabela++;
    // a classe só está na 5ª célula da linha
    // (no tablet o TabelaResponsiva tira da linha as células de prioridade 3 e o índice das seguintes muda: a posição só vale na tabela como foi escrita)
    if ((await page.locator("html").getAttribute("data-ui")) !== "tablet") {
      const foraDaQuinta = await page.evaluate(() => [...document.querySelectorAll(".col5-oculta-cel")].filter((el) => (el as HTMLTableCellElement).cellIndex !== 4).length);
      expect(foraDaQuinta, `${rota}: classe fora da 5ª coluna`).toBe(0);
    }
    const cabeca = page.locator("th.col5-oculta-cel").first();
    // no tablet abaixo de 900 px a coluna de prioridade 2 (.col-p2) também sai (vai para a linha secundária)
    const p2NoTablet = (await page.locator("html").getAttribute("data-ui")) === "tablet" && (page.viewportSize()?.width ?? 1200) < 900 && (await cabeca.evaluate((el) => el.classList.contains("col-p2")));
    await expect(cabeca, `${rota}: 5ª coluna`)[celular || p2NoTablet ? "toBeHidden" : "toBeVisible"]();
    // cabeçalho e 1ª linha com o mesmo número de colunas visíveis: célula sem a classe desalinharia a tabela
    const contagem = await page.evaluate(() => {
      const tabela = document.querySelector("table:has(.col5-oculta-cel)");
      const visiveis = (cels: Element[]) => cels.filter((c) => getComputedStyle(c).display !== "none").length;
      const cabecas = tabela ? [...tabela.querySelectorAll("thead tr:first-child > th")] : [];
      const linha = tabela?.querySelector("tbody tr:not(.skeleton-row):has(td:nth-child(2))");
      // sem linha de dados (lista vazia, o cabeçalho continua): não há o que alinhar
      return { th: visiveis(cabecas), td: linha ? visiveis([...linha.children]) : null };
    });
    if (celular && contagem.td !== null) expect(contagem.td, `${rota}: colunas visíveis do corpo = do cabeçalho`).toBe(contagem.th);
  }
  // abaixo de 768 px a interface é «celular» e as listas com dados viram cartões (sem tabela): lá só valem as conferências acima,
  // quando alguma tabela sobra (ex.: lista vazia com o cabeçalho); o mínimo de 3 tabelas vale onde a lista continua tabela
  if ((await page.locator("html").getAttribute("data-ui")) !== "celular") expect(comTabela, "listas com tabela conferidas").toBeGreaterThanOrEqual(3);
});
