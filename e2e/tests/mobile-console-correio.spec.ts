import { createHmac } from "node:crypto";
import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { apiUrl } from "./api-url";
import { conferirLayout, criarDono, entrarNoConsole } from "./helpers/console";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CD-35: «E-mail da empresa» no console do dono. O «Worker falso» assina a entrega como o Worker do Cloudflare; o envio cai no
// servidor de e-mail de testes. Os perfis dividem o banco: cada um procura as próprias mensagens por uma marca no assunto.
// Roda no computador e em todos os perfis de toque, claro e escuro.

const SEGREDO = process.env.E2E_CORREIO_SEGREDO ?? "segredo-e2e-do-correio-com-mais-de-32-caracteres";
const PARA = "contato@nitrous.test";

type Email = { de: string; assunto: string; texto?: string; html?: string; dmarc?: boolean; replyTo?: string; anexo?: { nome: string; conteudo: string } };

function mime(e: Email, id: string): string {
  const cabecalho = [
    ...(e.dmarc ? ["Authentication-Results: mx.cloudflare.net; dkim=pass; dmarc=pass; spf=pass"] : []),
    `From: Pessoa de Teste <${e.de}>`,
    `To: ${PARA}`,
    ...(e.replyTo ? [`Reply-To: ${e.replyTo}`] : []),
    `Subject: ${e.assunto}`,
    `Message-ID: <${id}@nitrous.test>`,
    "MIME-Version: 1.0",
  ];
  const parte = e.html ? `Content-Type: text/html; charset=utf-8\r\n\r\n${e.html}` : `Content-Type: text/plain; charset=utf-8\r\n\r\n${e.texto ?? ""}`;
  if (!e.anexo) return [...cabecalho, parte].join("\r\n");
  return [
    ...cabecalho,
    'Content-Type: multipart/mixed; boundary="limite-e2e"',
    "",
    "--limite-e2e",
    parte,
    "--limite-e2e",
    `Content-Type: application/octet-stream; name="${e.anexo.nome}"`,
    `Content-Disposition: attachment; filename="${e.anexo.nome}"`,
    "Content-Transfer-Encoding: base64",
    "",
    Buffer.from(e.anexo.conteudo).toString("base64"),
    "--limite-e2e--",
    "",
  ].join("\r\n");
}

async function entregar(request: APIRequestContext, e: Email, id: string): Promise<string> {
  const corpo = Buffer.from(mime(e, id));
  // data-real: a API só aceita carimbo de até 5 minutos da hora dela
  const carimbo = String(Math.floor(Date.now() / 1000));
  const para = encodeURIComponent(PARA);
  const de = encodeURIComponent(e.de);
  const assinatura = createHmac("sha256", SEGREDO).update(`${carimbo}\ncompleta\n${para}\n${de}\n`).update(corpo).digest("hex");
  const r = await request.post((await apiUrl(request)) + "/v1/entrada/correio", {
    headers: { "Content-Type": "message/rfc822", "X-Nitrous-Timestamp": carimbo, "X-Nitrous-Signature": assinatura, "X-Nitrous-Correio": "completa", "X-Nitrous-Para": para, "X-Nitrous-De": de },
    data: corpo,
  });
  expect(r.ok(), await r.text()).toBeTruthy();
  return (await r.json()).resultado as string;
}

const caixas = (page: Page) => page.getByRole("navigation", { name: "Caixas de e-mail" });
const leitura = (page: Page) => page.locator(".cm-leitura");

async function abrirConversa(page: Page, marca: string, caixa = "contato") {
  await page.evaluate((h) => { location.hash = h; }, `correio?caixa=${caixa}`);
  await page.getByLabel("Buscar mensagens").fill(marca);
  await page.getByRole("link", { name: new RegExp(marca) }).click();
  await expect(leitura(page).getByRole("heading", { level: 2, name: new RegExp(marca) })).toBeVisible();
}

async function fotografar(page: Page, info: TestInfo, nome: string) {
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `${nome} (${tema})`, tolerancia: 1 });
    await page.screenshot({ path: `test-results/telas/cd35-${info.project.name}-${nome}-${tema}.png`, animations: "disabled" });
  }
  await aplicarTema(page, "light");
}

test("e-mail da empresa: ler com segurança, responder, agendar, abrir chamado, modelos, bloquear e excluir", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  // data-real: marca única da rodada, para achar as próprias mensagens
  const marca = `${info.project.name}-${Date.now().toString(36)}`;
  const ana = { de: `ana.${marca}@nitrous.test`, assunto: `Orçamento ${marca}`, dmarc: true, anexo: { nome: "pagina.html", conteudo: "<script>alert(1)</script>" },
    html: '<p>Segue o pedido em https://exemplo.nitrous.test/pedido</p><img src="https://rastreador.nitrous.test/pixel.png"><script>alert(2)</script><p>&lt;script&gt;texto&lt;/script&gt;</p>' };
  expect(await entregar(request, ana, `a-${marca}`)).toBe("guardada");
  await entregar(request, { de: `sem.confirmacao.${marca}@nitrous.test`, assunto: `Longo ${marca} ${"assunto-sem-espaco".repeat(60)}`.slice(0, 998), replyTo: `outro.${marca}@nitrous.test`, texto: "" }, `b-${marca}`);
  await entregar(request, { de: email, assunto: `Suporte ${marca}`, dmarc: true, texto: `Não consigo emitir a nota. ${marca}` }, `c-${marca}`);

  const rastreadas: string[] = [];
  page.on("request", (r) => { if (r.url().includes("rastreador.nitrous.test")) rastreadas.push(r.url()); });
  await entrarNoConsole(page, email, segredo);
  if (!perfil(info).toque) await page.setViewportSize({ width: 1366, height: 768 });
  await page.evaluate(() => { location.hash = "correio"; });
  await expect(page.getByRole("heading", { level: 1, name: "E-mail da empresa" })).toBeVisible();
  await expect(caixas(page).getByRole("link", { name: /^Contato/ })).toBeVisible();

  // leitura: só texto, sem imagem remota, sem endereço clicável, anexo só para baixar
  await abrirConversa(page, ana.assunto);
  await expect(leitura(page).getByText("Remetente confirmado", { exact: true })).toBeVisible();
  await expect(leitura(page).locator(".cm-texto")).toContainText("<script>texto</script>");
  await expect(leitura(page).locator("img, iframe, .cm-texto a")).toHaveCount(0);
  await expect(leitura(page).getByText("exemplo.nitrous.test", { exact: true })).toBeVisible();
  await expect(leitura(page).getByText(/Página da internet ou imagem vetorial/)).toBeVisible();
  await expect(leitura(page).getByText(/Não há antivírus/)).toBeVisible();
  const baixado = page.waitForEvent("download");
  await leitura(page).getByRole("button", { name: "Baixar anexo pagina.html" }).click();
  expect((await baixado).suggestedFilename()).toBe("pagina.html");
  await conferirLayout(page, info, "correio-conversa");
  await fotografar(page, info, "conversa");

  // resposta ao remetente confirmado
  await leitura(page).getByRole("button", { name: "Responder mensagem" }).click();
  const responder = page.getByRole("dialog", { name: "Responder e-mail" });
  await expect(responder.getByLabel("Destinatário", { exact: true })).toHaveValue(ana.de);
  // o título da janela não encosta no primeiro campo
  const titulo = await responder.getByRole("heading", { name: "Responder e-mail" }).boundingBox();
  const primeiro = await responder.getByText("Destinatário", { exact: true }).boundingBox();
  expect(primeiro!.y - (titulo!.y + titulo!.height)).toBeGreaterThanOrEqual(8);
  await responder.getByLabel("Mensagem", { exact: true }).fill("Orçamento recebido. Retornaremos amanhã.");
  await fotografar(page, info, "responder");
  await responder.getByRole("button", { name: "Enviar resposta" }).click();
  await expect(responder).toBeHidden();
  await expect(leitura(page).getByText("Enviado", { exact: true })).toBeVisible();

  // remetente não confirmado: destinatário vazio, confirmação obrigatória, agendar e cancelar
  await abrirConversa(page, `Longo ${marca}`);
  await expect(leitura(page).getByText("Remetente não confirmado", { exact: true })).toBeVisible();
  await expect(leitura(page).getByText(/pede a resposta em outro endereço/)).toBeVisible();
  await expect(leitura(page).getByText("Mensagem sem texto.")).toBeVisible();
  await semRolagemLateral(page, { mensagem: "assunto de 998 caracteres", tolerancia: 1 });
  await leitura(page).getByRole("button", { name: "Abrir chamado" }).click();
  const chamado = page.getByRole("dialog", { name: "Abrir chamado de suporte" });
  await expect(chamado.getByText(/Remetente não identificado como usuário/)).toBeVisible();
  await chamado.getByRole("button", { name: "Fechar" }).click();
  await leitura(page).getByRole("button", { name: "Responder mensagem" }).click();
  await expect(responder.getByLabel("Destinatário", { exact: true })).toHaveValue("");
  await responder.getByRole("button", { name: "Usar este endereço" }).click();
  await responder.getByLabel("Mensagem", { exact: true }).fill("Confirme o seu cadastro, por favor.");
  await responder.getByRole("checkbox", { name: "Agendar o envio" }).check();
  // data-real: o agendamento precisa estar no futuro do relógio da API
  const depois = new Date(Date.now() + 2 * 86_400_000);
  await responder.getByLabel("Data e hora do envio").fill(depois.toISOString().slice(0, 16));
  await responder.getByRole("button", { name: "Agendar envio" }).click();
  await expect(responder.getByText("Confirme o destinatário para enviar.")).toBeVisible();
  await responder.getByRole("checkbox", { name: /Conferi o destinatário/ }).check();
  await responder.getByRole("button", { name: "Agendar envio" }).click();
  await expect(responder).toBeHidden();
  await expect(leitura(page).getByText("Envio agendado", { exact: true })).toBeVisible();
  await leitura(page).getByRole("button", { name: "Cancelar envio agendado" }).click();
  await expect(leitura(page).getByText("Envio cancelado", { exact: true }).first()).toBeVisible();

  // descartar com envio agendado avisa e cancela
  await leitura(page).getByRole("button", { name: "Responder mensagem" }).first().click();
  await responder.getByRole("button", { name: "Usar este endereço" }).click();
  await responder.getByLabel("Mensagem", { exact: true }).fill("Segundo aviso de cadastro.");
  await responder.getByRole("checkbox", { name: "Agendar o envio" }).check();
  await responder.getByLabel("Data e hora do envio").fill(depois.toISOString().slice(0, 16));
  await responder.getByRole("checkbox", { name: /Conferi o destinatário/ }).check();
  await responder.getByRole("button", { name: "Agendar envio" }).click();
  await expect(responder).toBeHidden();
  await leitura(page).getByRole("button", { name: "Descartar conversa" }).click();
  const descartar = page.getByRole("dialog", { name: "Descartar conversa" });
  await expect(descartar.getByText(/envio agendado será cancelado/)).toBeVisible();
  await descartar.getByRole("button", { name: "Descartar e cancelar envio" }).click();
  await expect(descartar).toBeHidden();
  await expect(leitura(page).getByRole("button", { name: "Restaurar conversa" })).toBeVisible();
  await expect(leitura(page).getByRole("button", { name: "Cancelar envio agendado" })).toHaveCount(0);

  // chamado a partir do remetente confirmado que é usuário de uma empresa
  await abrirConversa(page, `Suporte ${marca}`);
  await leitura(page).getByRole("button", { name: "Abrir chamado" }).click();
  await chamado.getByLabel("Motivo (obrigatório").fill("Cliente pediu suporte por e-mail");
  await chamado.getByRole("button", { name: "Abrir chamado" }).click();
  await expect(leitura(page).getByRole("link", { name: "Ver chamado aberto" })).toBeVisible();
  // o endereço com cara de botão não leva o sublinhado do navegador
  await expect(leitura(page).getByRole("link", { name: "Ver chamado aberto" })).toHaveCSS("text-decoration-line", "none");

  // arquivar
  await leitura(page).getByRole("button", { name: "Arquivar conversa" }).click();
  await expect(leitura(page).getByRole("button", { name: "Desarquivar conversa" })).toBeVisible();
  await abrirConversa(page, `Suporte ${marca}`, "arquivados");

  // modelo de mensagem e e-mail novo
  await page.evaluate(() => { location.hash = "correio?caixa=contato"; });
  await page.getByRole("button", { name: "Gerenciar endereços" }).click();
  const gerenciar = page.getByRole("dialog", { name: "Endereços de e-mail da empresa" });
  await gerenciar.getByLabel("Nome do modelo").fill(`Modelo ${marca}`);
  await gerenciar.getByLabel("Assunto do modelo (opcional)").fill(`Proposta ${marca}`);
  await gerenciar.getByLabel("Texto do modelo").fill("Segue a nossa proposta comercial.");
  await gerenciar.getByRole("button", { name: "Criar modelo" }).click();
  await expect(gerenciar.getByRole("button", { name: `Editar modelo Modelo ${marca}` })).toBeVisible();
  await fotografar(page, info, "enderecos");
  await gerenciar.getByRole("button", { name: "Fechar" }).click();
  await page.getByRole("button", { name: "Escrever e-mail" }).click();
  const novo = page.getByRole("dialog", { name: "Novo e-mail" });
  await novo.getByLabel("Destinatário", { exact: true }).fill(ana.de);
  await novo.getByLabel("Modelo de mensagem").selectOption({ label: `Modelo ${marca}` });
  await expect(novo.getByLabel("Assunto", { exact: true })).toHaveValue(`Proposta ${marca}`);
  // modelo escolhido sobre texto já digitado: pergunta antes de substituir
  await novo.getByLabel("Mensagem", { exact: true }).fill("Texto já digitado");
  await novo.getByLabel("Modelo de mensagem").selectOption({ label: `Modelo ${marca}` });
  await novo.getByRole("button", { name: "Manter texto digitado" }).click();
  await expect(novo.getByLabel("Mensagem", { exact: true })).toHaveValue("Texto já digitado");
  await novo.getByLabel("Modelo de mensagem").selectOption({ label: `Modelo ${marca}` });
  await novo.getByRole("button", { name: "Substituir pelo modelo" }).click();
  await expect(novo.getByLabel("Mensagem", { exact: true })).toHaveValue("Segue a nossa proposta comercial.");
  await novo.getByRole("button", { name: "Enviar e-mail" }).click();
  await expect(novo).toBeHidden();
  await expect(leitura(page).getByRole("heading", { level: 2, name: `Proposta ${marca}` })).toBeVisible();

  // bloquear: a próxima mensagem do mesmo endereço não é guardada
  await abrirConversa(page, ana.assunto);
  await leitura(page).getByRole("button", { name: "Bloquear remetente" }).first().click();
  const bloquear = page.getByRole("dialog", { name: "Bloquear remetente" });
  await bloquear.getByLabel("Motivo (obrigatório").fill("Mensagens repetidas sem interesse");
  await bloquear.getByRole("button", { name: "Bloquear remetente" }).click();
  await expect(bloquear).toBeHidden();
  expect(await entregar(request, ana, `d-${marca}`)).toBe("bloqueada");
  await page.getByRole("button", { name: "Gerenciar endereços" }).click();
  await gerenciar.getByRole("button", { name: `Desbloquear ${ana.de}` }).click();
  await expect(gerenciar.getByRole("button", { name: `Desbloquear ${ana.de}` })).toHaveCount(0);
  await gerenciar.getByRole("button", { name: "Fechar" }).click();

  // excluir com motivo
  await abrirConversa(page, ana.assunto);
  await leitura(page).getByRole("button", { name: "Excluir conversa" }).click();
  const excluir = page.getByRole("dialog", { name: "Excluir conversa" });
  await excluir.getByLabel("Motivo (obrigatório").fill("Pedido de exclusão do titular");
  await excluir.getByRole("button", { name: "Excluir conversa" }).click();
  await expect(excluir).toBeHidden();
  await expect(page).not.toHaveURL(/[?&]c=/);
  await page.getByLabel("Buscar mensagens").fill(ana.assunto);
  await expect(page.getByText("Nenhuma mensagem encontrada")).toBeVisible();

  expect(rastreadas, "nada é carregado de fora a partir do e-mail").toEqual([]);
  await conferirLayout(page, info, "correio-lista");
  await fotografar(page, info, "lista");
  // as demais larguras do computador e o celular no sentido das medidas pedidas
  if (!perfil(info).toque) {
    await page.setViewportSize({ width: 1920, height: 1080 });
    await abrirConversa(page, `Proposta ${marca}`, "enviados");
    await fotografar(page, info, "1920");
  }
});
