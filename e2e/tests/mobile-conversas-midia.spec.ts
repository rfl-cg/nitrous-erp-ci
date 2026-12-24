import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { lerDownload } from "./helpers/arquivos";
import { apiLogada, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// conversas-57: o arquivo que o cliente manda pelo WhatsApp (foto e planilha ficam; o que não é aceito fica só o aviso), apagar um
// arquivo, o «Ler pedido» a partir da conversa (nada grava antes de «Adicionar», e número sem cadastro não entra no pedido de um
// cliente) e os relatórios de visita sem venda e de produtividade de campo. A mensagem chega
// pelo provedor de teste da mensageria (nunca existe em produção): nada fala com um provedor de verdade.

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");
const CSV = "Produto;Qtd;Unidade\nCabo USB;3;\n";

test("arquivo recebido na conversa: ver, baixar e «Ler pedido» com o cliente da conversa", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "midia", empresa: "Mídia E2E", nome: "Operador Mídia", base }, info);
  const { toque, largura } = perfil(info);
  await api.put("/canais-mensagem/whatsapp", { provedor: "fake", ativo: true, remetente: "5575900000000" });
  const lojas = await api.get("/lojas");
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Maria Anexo", celular: "(75) 99999-0301", email: emailUnico("maria.anexo", info) });
  await api.post("/produtos", { nome: "Cabo USB", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  const receber = (categoria: string, nome: string, conteudo: Buffer, contato = "(75) 99999-0301") =>
    api.post("/teste/mensageria/arquivo", { contato, categoria, nome, conteudo: conteudo.toString("base64") });
  await receber("documento", "outro.csv", Buffer.from(CSV), "(75) 99999-0302"); // número sem cadastro: fica em segundo na lista
  await receber("imagem", "foto.png", PNG);
  await receber("documento", "pedido.csv", Buffer.from(CSV));
  await receber("documento", "pagina.pdf", Buffer.from("<html><script>alert(1)</script></html>"));

  await entrar(page, api.email, { exato: true, titulo: "Operador" });
  await page.goto("/vendas/conversas");
  await page.getByTestId("conversa-item").first().click();
  const fio = page.getByTestId("conversa-fio");
  const arquivos = fio.getByTestId("conversa-arquivo");
  await expect(arquivos).toHaveCount(3);
  await expect(fio.locator('[data-testid="conversa-arquivo"][data-estado="guardada"]')).toHaveCount(2);
  await expect(fio.locator('[data-testid="conversa-arquivo"][data-estado="tipo"]')).toContainText("não é aceito");
  await expect(fio.locator(".cv-foto img")).toBeVisible();

  // o download volta com os bytes do arquivo e o nome dele
  const planilha = arquivos.filter({ hasText: "pedido.csv" });
  const baixado = page.waitForEvent("download");
  await planilha.getByTestId("conversa-baixar").click();
  const d = await baixado;
  expect(d.suggestedFilename()).toBe("pedido.csv");
  expect(await lerDownload(d, "utf8")).toBe(CSV);

  await semRolagemLateral(page);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    if (toque) await verificaLayout(page, { formularios: true, conteudo: ".cv-pg" });
    await page.screenshot({ path: info.outputPath(`conversa-arquivos-${tema}.png`), fullPage: true });
  }
  await aplicarTema(page, "light");

  // apagar um arquivo pede confirmação; a mensagem fica, o arquivo sai
  await arquivos.filter({ has: page.locator(".cv-foto") }).getByTestId("conversa-apagar-arquivo").click();
  const confirma = page.locator(".modal-overlay");
  await expect(confirma).toContainText("O arquivo sai de vez do sistema");
  await semRolagemLateral(page);
  if (toque) await verificaLayout(page, { navegacao: ".modal-overlay button" });
  await page.screenshot({ path: info.outputPath("conversa-apagar-arquivo.png") });
  await confirma.getByRole("button", { name: "Apagar", exact: true }).click();
  await expect(fio.locator('[data-testid="conversa-arquivo"][data-estado="apagada"]')).toContainText("Arquivo apagado");
  await expect(arquivos).toHaveCount(3);
  await page.screenshot({ path: info.outputPath("conversa-arquivo-apagado.png") });

  // «Ler pedido»: rascunho para conferir; nada é gravado antes do toque
  await planilha.getByTestId("conversa-ler-pedido").click();
  const modal = page.getByTestId("conversa-ler-modal");
  await expect(modal.getByTestId("ler-linha")).toHaveCount(1);
  await expect(modal.getByTestId("ler-linha")).toHaveAttribute("data-situacao", "casou");
  expect((await api.get("/orcamentos")).items).toHaveLength(0);
  await semRolagemLateral(page);
  if (toque) await verificaLayout(page, { navegacao: ".cv-rascunho button", conteudo: ".cv-rascunho" });
  await page.screenshot({ path: info.outputPath("conversa-ler-pedido.png") });
  await modal.getByTestId("ler-aplicar").click();
  await expect(modal.getByTestId("conversa-ler-feito")).toBeVisible();
  await expect.poll(async () => (await api.get("/orcamentos")).items.map((o: { cliente_nome: string }) => o.cliente_nome)).toEqual(["Maria Anexo"]);
  await modal.getByTestId("conversa-abrir-orcamento").click();
  await expect(page).toHaveURL(/\/orcamentos\//);
  // até 900 px a lista e a conversa se alternam; a tela do orçamento abre por cima das duas
  if (largura <= 900) await expect(page.getByTestId("conversa-fio")).toHaveCount(0);

  // o arquivo de um número sem cadastro não entra no pedido em andamento de outra pessoa: a tela diz por onde sair
  await page.goto("/vendas/conversas");
  await page.getByTestId("conversa-item").nth(1).click();
  await page.getByTestId("conversa-fio").getByTestId("conversa-ler-pedido").click();
  await expect(modal.getByTestId("ler-linha")).toHaveCount(1);
  await modal.getByTestId("ler-aplicar").click();
  await expect(modal.getByTestId("conversa-ler-erro")).toContainText("não tem um cliente certo pelo número");
  await expect(modal.getByTestId("conversa-ler-saida").getByRole("button", { name: "Novo orçamento" })).toBeVisible();
  await semRolagemLateral(page);
  if (toque) await verificaLayout(page, { navegacao: ".cv-rascunho button", conteudo: ".cv-rascunho" });
  await page.screenshot({ path: info.outputPath("conversa-ler-recusado.png") });
  const orcamentos = (await api.get("/orcamentos")).items;
  expect(orcamentos).toHaveLength(1);
  expect((await api.get(`/orcamentos/${orcamentos[0].id}`)).itens).toMatchObject([{ quantidade: expect.stringMatching(/^3/) }]);
});

test("arquivos de números sem cadastro: ver o espaço e apagar de uma vez, com confirmação", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "espaco", empresa: "Espaço E2E", nome: "Operador Espaço", base }, info);
  const { toque } = perfil(info);
  await api.put("/canais-mensagem/whatsapp", { provedor: "fake", ativo: true, remetente: "5575900000000" });
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Guardado", celular: "(75) 99999-0401", email: emailUnico("guardado", info) });
  const receber = (contato: string, nome: string) =>
    api.post("/teste/mensageria/arquivo", { contato, categoria: "imagem", nome, conteudo: PNG.toString("base64") });
  await receber("(75) 99999-0401", "do-cliente.png");
  await receber("(75) 99999-0402", "um.png");
  await receber("(75) 99999-0403", "dois.png");
  await expect.poll(async () => (await api.get("/conversas/espaco-sem-cadastro")).arquivos).toBe(2);

  await entrar(page, api.email, { exato: true, titulo: "Operador" });
  await page.goto("/vendas/conversas");
  const linha = page.getByTestId("conversa-espaco");
  await expect(linha).toContainText("Arquivos de números sem cadastro");
  await expect(linha).toContainText("256");
  await semRolagemLateral(page);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    if (toque) await verificaLayout(page, { formularios: true, conteudo: ".cv-pg" });
    await page.screenshot({ path: info.outputPath(`conversa-espaco-${tema}.png`), fullPage: true });
    console.log(`TELA conversa-espaco-${tema}-${info.project.name} ` + (await page.screenshot({ type: "jpeg", quality: 55, fullPage: true })).toString("base64"));
  }

  await linha.getByTestId("conversa-espaco-liberar").click();
  const modal = page.locator(".modal-overlay");
  await expect(modal.getByTestId("conversa-espaco-resumo")).toContainText("2 arquivos");
  await expect(modal.getByTestId("conversa-espaco-resumo")).toContainText("O texto das conversas continua");
  await semRolagemLateral(page);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    if (toque) await verificaLayout(page, { navegacao: ".modal-overlay button", formularios: true, conteudo: ".modal-overlay" });
    await page.screenshot({ path: info.outputPath(`conversa-espaco-confirmar-${tema}.png`) });
    console.log(`TELA conversa-espaco-confirmar-${tema}-${info.project.name} ` + (await page.screenshot({ type: "jpeg", quality: 55, fullPage: false })).toString("base64"));
  }
  await aplicarTema(page, "light");
  // cancelar não apaga nada
  await modal.getByRole("button", { name: "Cancelar" }).click();
  expect((await api.get("/conversas/espaco-sem-cadastro")).arquivos).toBe(2);

  await linha.getByTestId("conversa-espaco-liberar").click();
  await expect(modal.getByTestId("conversa-espaco-resumo")).toContainText("saem de vez");
  // o que chega com a confirmação aberta não sai junto
  await receber("(75) 99999-0404", "tres.png");
  await expect.poll(async () => (await api.get("/conversas/espaco-sem-cadastro")).arquivos).toBe(3);
  await modal.getByTestId("conversa-espaco-apagar").click();
  await expect(page.getByText("2 arquivos apagados")).toBeVisible();
  await expect(linha).toBeVisible();

  // o último: a frase no singular, e a linha some
  await linha.getByTestId("conversa-espaco-liberar").click();
  await expect(modal.getByTestId("conversa-espaco-resumo")).toContainText("1 arquivo (");
  await expect(modal.getByTestId("conversa-espaco-resumo")).toContainText("sai de vez");
  await modal.getByTestId("conversa-espaco-apagar").click();
  await expect(page.getByText("1 arquivo apagado")).toBeVisible();
  await expect(linha).toHaveCount(0);

  // a mensagem continua, sem o arquivo; o do cliente cadastrado fica
  await page.getByTestId("conversa-item").first().click();
  const arquivo = page.getByTestId("conversa-fio").getByTestId("conversa-arquivo");
  await expect(arquivo).toHaveAttribute("data-estado", "apagada");
  const conversas = (await api.get("/conversas")).items as { id: string; contato: string }[];
  const doCliente = await api.get(`/conversas/${conversas.find((c) => c.contato.endsWith("0401"))!.id}`);
  expect(doCliente.mensagens[0].arquivo.estado).toBe("guardada");
});

test("visitas: relatórios de visita sem venda e de produtividade de campo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "campo.rel", empresa: "Campo Rel E2E", nome: "Dono Campo", base }, info);
  const lojas = await api.get("/lojas");
  const grupo = await api.post("/grupos-acesso", { nome: "Vendedor de campo", permissoes: ["rotas.visitar", "cadastros.clientes.ver"] });
  const email = emailUnico("campo.rel.vend", info);
  const vend = await api.post("/funcionarios", { nome: "Vera Campo", email, lojas: [lojas[0].id], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercearia Visita", vendedor_id: vend.id });
  const doVendedor = await apiLogada(request, email);
  // data-real: o check-in é aceito só perto de agora, e o relatório abre no mês corrente
  await doVendedor.post("/campo/visitas", { id: crypto.randomUUID(), cliente_id: cliente.id, checkin_em: new Date().toISOString(), resultado: "sem_pedido", motivo_sem_pedido: "Estoque cheio" });

  await entrar(page, api.email, { exato: true, titulo: "Dono" });
  await page.goto("/relatorios/vendas");
  await page.getByTestId("relatorio-crm-visitas-sem-venda").click();
  await expect(page.getByTestId("rel-tabela")).toContainText("Estoque cheio");
  await expect(page.getByTestId("rel-cartoes")).toContainText("100.0%");
  await semRolagemLateral(page);
  if (info.project.use.isMobile) await verificaLayout(page, { navegacao: ".top, .gv" });

  await page.goto("/relatorios/vendas/crm-produtividade-campo");
  await expect(page.getByTestId("rel-tabela")).toContainText("Vera Campo");
  await expect(page.getByTestId("rel-cartoes")).toContainText("Vendedores em campo");
  await semRolagemLateral(page);
  if (info.project.use.isMobile) await verificaLayout(page, { navegacao: ".top, .gv" });
});
