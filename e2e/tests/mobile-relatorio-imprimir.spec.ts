import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { sqlNoBanco } from "./helpers/banco";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { botaoImprimir } from "./helpers/relatorios";

// PRINT-02: com a identificação ligada pela empresa, imprimir pela tela leva a marca do PDF (diagonal e rodapé) e o Ctrl+P por fora traz só
// o aviso; desligada, imprime como sempre, sem pedir nada ao servidor.
test("impressão do relatório leva a identificação e o que sai por fora fica bloqueado", async ({ page, request }, info) => {
  await page.addInitScript(() => {
    (window as unknown as { __impressoes: number }).__impressoes = 0;
    window.print = () => { (window as unknown as { __impressoes: number }).__impressoes++; };
  });
  const api = await empresaPorApi(request, { prefixo: "imp-rel", empresa: "Impressão E2E", nome: "Dona Impressão", base }, info);
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Impresso" });
  await entrar(page, api.email, { aguardarSaida: true });
  const impressoes = () => page.evaluate(() => (window as unknown as { __impressoes: number }).__impressoes);
  const pedidos: string[] = [];
  page.on("request", (r) => { if (r.url().includes("/impressao")) pedidos.push(r.url()); });

  await page.goto("/relatorios/cadastros/clientes");
  await expect(await botaoImprimir(page)).toBeEnabled({ timeout: 30_000 });
  await (await botaoImprimir(page)).click();
  await expect.poll(impressoes).toBe(1);
  expect(pedidos).toEqual([]);

  await api.put("/config/alcada/opcoes", { links_por_mensagem: false, exportacao: { motivo_acima: null, aprovar_acima: null, marca: true } });
  const ligou = sqlNoBanco(`UPDATE acesso_config SET modo = '{"relatorios":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${api.email}')`, process.env.E2E_DB_LIMITES);
  test.skip(!ligou, "sem E2E_DB_LIMITES para ligar o módulo");
  await page.reload();
  await expect(await botaoImprimir(page)).toBeEnabled({ timeout: 30_000 });

  // por fora (menu do navegador): só o aviso
  await page.emulateMedia({ media: "print" });
  await expect(page.getByTestId("impressao-bloqueio")).toBeVisible();
  await expect(page.getByText("Cliente Impresso").filter({ visible: true })).toHaveCount(0); // a tabela repete o nome em duas colunas
  await page.emulateMedia({ media: "screen" });
  await expect(page.getByTestId("impressao-bloqueio")).toBeHidden();
  await semRolagemLateral(page);

  // pelo botão: autoriza, marca e imprime (o reload zerou o contador)
  await (await botaoImprimir(page)).click();
  await expect.poll(impressoes).toBe(1);
  expect(pedidos).toHaveLength(1);
  await page.emulateMedia({ media: "print" });
  await expect(page.getByTestId("impressao-marca")).toBeVisible();
  await expect(page.getByTestId("impressao-marca")).toContainText("Dona Impressão");
  await expect(page.getByTestId("impressao-rodape")).toContainText("Impressão E2E");
  await expect(page.getByText("Cliente Impresso").first()).toBeVisible();
  await expect(page.getByTestId("impressao-bloqueio")).toHaveCount(0);
  await page.emulateMedia({ media: "screen" });

  // as telas com consulta própria e a de contas bancárias também bloqueiam o que sai por fora e oferecem o botão
  for (const caminho of ["vendas/carteira-em-risco", "estoque/custo-que-subiu", "estoque/custo-defasado", "financeiro/contas-bancarias"]) {
    await page.goto(`/relatorios/${caminho}`);
    await expect(page.getByTestId("rel-imprimir"), caminho).toBeVisible({ timeout: 30_000 });
    await page.emulateMedia({ media: "print" });
    await expect(page.getByTestId("impressao-bloqueio"), caminho).toBeVisible();
    await page.emulateMedia({ media: "screen" });
    await semRolagemLateral(page);
  }
  await page.goto("/relatorios/cadastros/clientes");
  await expect(await botaoImprimir(page)).toBeEnabled({ timeout: 30_000 });

  // com aprovação pedida, a impressão abre o pedido em vez de sair
  await api.put("/config/alcada/opcoes", { links_por_mensagem: false, exportacao: { motivo_acima: null, aprovar_acima: 0, marca: true } });
  await (await botaoImprimir(page)).click();
  await expect(page.getByRole("dialog")).toContainText("Informe o motivo da impressão");
  await page.getByLabel("Motivo da impressão", { exact: true }).fill("Conferência");
  await page.getByTestId("exportacao-baixar").click();
  await expect(page.getByRole("dialog")).toContainText("Esta impressão precisa de aprovação");
  await expect(page.getByTestId("exportacao-pedir")).toBeEnabled();
  expect(await impressoes()).toBe(0);
});

test("com a exportação controlada, o relatório personalizado não sai na impressão por fora", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "imp-pers", empresa: "Impressão Personalizada", nome: "Dona Impressão", base }, info);
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Impresso" });
  await api.put("/config/alcada/opcoes", { links_por_mensagem: false, exportacao: { motivo_acima: null, aprovar_acima: null, marca: true } });
  const ligou = sqlNoBanco(`UPDATE acesso_config SET modo = '{"relatorios":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${api.email}')`, process.env.E2E_DB_LIMITES);
  test.skip(!ligou, "sem E2E_DB_LIMITES para ligar o módulo");
  const fontes = (await api.get("/relatorios-personalizados/fontes")) as { id: string; colunas: { id: string }[] }[];
  const fonte = fontes.find((f) => f.id === "clientes")!;
  const salvo = await api.post("/relatorios-personalizados", {
    nome: "Clientes controlados", visibilidade: "eu", definicao: { fonte: fonte.id, colunas: fonte.colunas.map((c) => c.id) },
  });
  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto(`/relatorios/personalizados/${salvo.id}`);
  const dados = page.getByText("Cliente Impresso").filter({ visible: true });
  await expect(dados.first()).toBeVisible({ timeout: 30_000 });
  await page.emulateMedia({ media: "print" });
  await expect(page.getByTestId("impressao-bloqueio")).toBeVisible();
  await expect(dados).toHaveCount(0);
  await page.emulateMedia({ media: "screen" });
  await expect(page.getByTestId("impressao-bloqueio")).toBeHidden();
});
