import { expect, test, type Page } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { apiLogada, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// SONDA da revisão (descartável): só tira fotos das telas e reprova no fim para o relatório ser enviado.
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");

test("sonda: fotos das telas", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  if (!info.project.use.hasTouch) await page.setViewportSize({ width: 1366, height: 768 });
  const api = await empresaPorApi(request, { prefixo: "sonda", empresa: "Sonda E2E", nome: "Operador Sonda", base }, info);
  await api.put("/canais-mensagem/whatsapp", { provedor: "fake", ativo: true, remetente: "5575900000000" });
  const lojas = await api.get("/lojas");
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Maria Anexo", celular: "(75) 99999-0301", email: emailUnico("maria.sonda", info) });
  await api.post("/produtos", { nome: "Cabo USB tipo C reforçado com nylon trançado de 2 metros", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "1" }] });
  await api.post("/produtos", { nome: "Cabo HDMI 1m", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  await api.post("/produtos", { nome: "Cabo HDMI 3m", custo: "12,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  const receber = (contato: string, categoria: string, nome: string, conteudo: Buffer) =>
    api.post("/teste/mensageria/arquivo", { contato, categoria, nome, conteudo: conteudo.toString("base64") });
  const um = "(75) 99999-0301";
  const csv = Buffer.from("Produto;Qtd;Unidade\nCabo USB tipo C reforçado com nylon trançado de 2 metros;30;\nCabo HDMI;2;\nParafuso que não existe no cadastro;5;caixa\n");
  await receber(um, "imagem", "foto.png", PNG);
  await receber(um, "audio", "", Buffer.concat([Buffer.from("OggS"), Buffer.alloc(64)]));
  await receber(um, "documento", "relacao_completa_de_materiais_para_a_obra_do_predio_central_versao_final_revisada_2026.pdf", Buffer.from("%PDF-1.4\n x"));
  await receber(um, "documento", "pedido.csv", csv);
  await receber(um, "documento", "pagina.pdf", Buffer.from("<html><script>alert(1)</script></html>"));
  await receber("(75) 98888-0000", "documento", "desconhecido.csv", csv);

  const grupo = await api.post("/grupos-acesso", { nome: "Vendedor de campo", permissoes: ["rotas.visitar", "cadastros.clientes.ver"] });
  const email = emailUnico("sonda.vend", info);
  const vend = await api.post("/funcionarios", { nome: "Vera Campo de Sobrenome Bem Comprido", email, lojas: [lojas[0].id], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercearia Visita", vendedor_id: vend.id });
  const doVendedor = await apiLogada(request, email);
  // data-real: sonda descartável, o check-in só vale perto de agora
  await doVendedor.post("/campo/visitas", { id: crypto.randomUUID(), cliente_id: cliente.id, checkin_em: new Date().toISOString(), resultado: "sem_pedido", motivo_sem_pedido: "Comprador ausente, Estoque cheio, Preço, Loja fechada, Já comprou com outro, Out" });

  const fotos = async (nome: string, pagina: Page = page) => {
    for (const tema of TEMAS) {
      await aplicarTema(pagina, tema);
      const erro = await semRolagemLateral(pagina).then(() => "", (e: Error) => e.message.split("\n")[0]);
      console.log(`SONDA ${info.project.name} ${nome} ${tema} lateral=${erro || "ok"}`);
      await info.attach(`${nome}-${tema}`, { body: await pagina.screenshot(), contentType: "image/png" });
    }
    await aplicarTema(pagina, "light");
  };

  await entrar(page, api.email, { exato: true, titulo: "Operador" });
  await page.goto("/vendas/conversas");
  await page.getByTestId("conversa-item").filter({ hasText: "Maria Anexo" }).click();
  const fio = page.getByTestId("conversa-fio");
  await expect(fio.getByTestId("conversa-arquivo")).toHaveCount(5);
  await fotos("conversa-fim");
  await fio.getByTestId("conversa-arquivo").first().scrollIntoViewIfNeeded();
  await expect(fio.locator(".cv-foto img")).toBeVisible();
  await fotos("conversa-inicio");
  await fio.getByTestId("conversa-arquivo").filter({ hasText: "pedido.csv" }).getByTestId("conversa-ler-pedido").click();
  const modal = page.getByTestId("conversa-ler-modal");
  await expect(modal.getByTestId("ler-linha")).toHaveCount(3);
  await fotos("ler-pedido");
  await modal.getByTestId("ler-aplicar").click();
  await expect(modal.getByTestId("conversa-ler-feito")).toBeVisible();
  await fotos("ler-feito");

  // número SEM cadastro, com o pedido da Maria ainda vivo
  await page.goto("/vendas/conversas");
  await page.getByTestId("conversa-item").filter({ hasNotText: "Maria Anexo" }).first().click();
  await fio.getByTestId("conversa-ler-pedido").click();
  await expect(modal.getByTestId("ler-linha")).toHaveCount(3);
  await fotos("ler-desconhecido");
  await modal.getByTestId("ler-aplicar").click();
  await expect(modal.getByTestId("conversa-ler-feito").or(modal.getByTestId("conversa-ler-erro"))).toBeVisible();
  await fotos("ler-desconhecido-feito");
  console.log(`SONDA orcamentos ${JSON.stringify((await api.get("/orcamentos")).items.map((o: { cliente_nome: string; total: string }) => [o.cliente_nome, o.total]))}`);

  await page.goto("/relatorios/vendas/crm-visitas-sem-venda");
  await expect(page.getByTestId("rel-tabela")).toContainText("Estoque cheio");
  await fotos("rel-motivos");
  await page.goto("/relatorios/vendas/crm-produtividade-campo");
  await expect(page.getByTestId("rel-tabela")).toContainText("Vera Campo");
  await fotos("rel-produtividade");
  expect(1, "reprova de propósito para enviar o relatório").toBe(2);
});
