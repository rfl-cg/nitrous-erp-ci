import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { lerDownload } from "./helpers/arquivos";
import { apiLogada, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// conversas-57: o arquivo que o cliente manda pelo WhatsApp (foto e planilha ficam; o que não é aceito fica só o aviso), o «Ler pedido» a
// partir da conversa (nada grava antes de «Adicionar») e os relatórios de visita sem venda e de produtividade de campo. A mensagem chega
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
  const receber = (categoria: string, nome: string, conteudo: Buffer) =>
    api.post("/teste/mensageria/arquivo", { contato: "(75) 99999-0301", categoria, nome, conteudo: conteudo.toString("base64") });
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
