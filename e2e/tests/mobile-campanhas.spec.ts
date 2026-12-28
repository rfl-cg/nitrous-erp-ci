import { expect, test } from "@playwright/test";
import { emailsPara, textoDoEmail } from "./helpers/mailpit";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { verificaCaixaNaTela } from "./helpers/layout";
import { SENHA } from "./helpers/empresa";
import { apiUrl } from "./api-url";
import { TEMPO } from "./helpers/tempos";

const segredo = process.env.E2E_MARKETING_WEBHOOK;

test("cria, agenda e acompanha a entrega de uma promoção", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.skip(!segredo, "A pilha precisa do Mailpit de marketing e do segredo do webhook de teste.");
  test.setTimeout(TEMPO.outro(100_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  if (!hasTouch) await page.setViewportSize({ width: 1366, height: 900 });
  const sufixo = `${Date.now()}-${info.project.name}`;
  const adminEmail = `mk-campanha-${sufixo}@nitrous.test`;
  const clienteEmail = `mk-destino-${sufixo}@nitrous.test`;
  try {
    const conta = await cadastrarConfirmado(page.request, "/v1/auth/cadastro?modo=cookie", { data: {
      empresa: "Campanhas E2E", nome: "Admin", email: adminEmail, senha: SENHA,
    } });
    expect(conta.ok(), await conta.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await conta.json()).access_token}` };
    const acesso = await page.request.post("/v1/primeiro-acesso/encerrar", { headers, data: { acao: "dispensar" } });
    expect(acesso.ok(), await acesso.text()).toBeTruthy();
    const cliente = await page.request.post("/v1/clientes", { headers, data: { nome: "Cliente Campanha", tipo_pessoa: "PF", email: clienteEmail } });
    expect(cliente.ok(), await cliente.text()).toBeTruthy();
    const consentimento = await page.request.put(`/v1/clientes/${(await cliente.json()).id}/consentimento-email`, {
      headers, data: { ativo: true, origem: "campo" },
    });
    expect(consentimento.ok(), await consentimento.text()).toBeTruthy();

    await page.goto("/marketing/promocoes");
    await page.getByRole("button", { name: "Nova promoção" }).click();
    await page.getByLabel("Nome da promoção").fill("Oferta E2E");
    await verificaCaixaNaTela(page, ".mk-editor", { larguras: [1366, 1920] });
    await page.getByRole("button", { name: "Continuar para conteúdo" }).click();
    await page.getByLabel("Assunto", { exact: true }).fill("Semana de ofertas");
    await page.getByLabel("Texto de prévia").fill("Preços da semana");
    await page.getByRole("button", { name: "Adicionar título" }).click();
    await page.getByLabel("Título", { exact: true }).fill("Olá, {{primeiro_nome}}");
    await page.getByRole("button", { name: "Celular", exact: true }).click();
    await expect(page.getByRole("button", { name: "Olá, Cliente" })).toBeVisible();
    await verificaCaixaNaTela(page, ".mk-editor", { larguras: [1366, 1920] });
    await page.getByRole("button", { name: "Continuar para envio" }).click();
    await expect(page.getByRole("heading", { name: "Previsão de envio" })).toBeVisible();
    await page.getByRole("combobox", { name: "Envio", exact: true }).selectOption("agendar");
    await page.getByLabel("Data e hora (Bahia)").fill("2020-01-01T08:00");
    await verificaCaixaNaTela(page, ".mk-editor", { larguras: [1366, 1920] });
    await page.getByRole("button", { name: "Revisar promoção" }).click();
    await page.getByLabel("Endereços de teste").fill(adminEmail);
    await page.getByRole("button", { name: "Enviar teste" }).click();
    await expect(page.getByText("E-mail de teste enviado.")).toBeVisible();
    await verificaCaixaNaTela(page, ".mk-editor", { larguras: [1366, 1920] });
    await page.getByRole("button", { name: "Agendar promoção" }).click();

    const linha = page.getByRole("listitem").filter({ hasText: "Oferta E2E" });
    await expect(page.getByText("Promoção colocada na fila.")).toBeVisible();
    await linha.getByRole("button", { name: "Relatório" }).click();
    const metricas = page.locator(".mk-metricas");
    await expect(metricas.getByText("Enviados", { exact: true }).locator("..").locator("dd")).toHaveText("1", { timeout: 70_000 });
    const campanhas = await page.request.get("/v1/marketing/campanhas", { headers });
    expect(campanhas.ok(), await campanhas.text()).toBeTruthy();
    const campanha = (await campanhas.json()).items[0];
    const relatorio = await page.request.get(`/v1/marketing/campanhas/${campanha.id}/relatorio`, { headers });
    expect(relatorio.ok(), await relatorio.text()).toBeTruthy();
    const envio = (await relatorio.json()).destinatarios.items[0];
    const eventos = await page.request.post(`${await apiUrl(page.request)}/v1/publico/email/brevo-webhook`, {
      headers: { Authorization: `Bearer ${segredo}` },
      data: ["delivered", "opened", "click"].map((event) => ({
        event, email: clienteEmail, "message-id": envio.id, ts_event: Math.floor(Date.now() / 1000), link: "https://wa.me/5571999990000",
      })),
    });
    expect(eventos.ok(), await eventos.text()).toBeTruthy();
    for (const metr of ["Entregues", "Abertos", "Clicados"]) {
      await expect(metricas.getByText(metr, { exact: true }).locator("..").locator("dd")).toHaveText("1");
    }
    await expect(page.getByRole("heading", { name: "Vendas depois do clique" })).toBeVisible();
    await verificaCaixaNaTela(page, ".mk-relatorio", { larguras: [1366, 1920] });
    await expect.poll(async () => (await emailsPara(page.request, clienteEmail)).length).toBe(1);
    const [email] = await emailsPara(page.request, clienteEmail);
    const texto = await textoDoEmail(page.request, email.ID);
    const link = texto.match(/https?:\/\/[^\s<>]+\/d\/[A-Za-z0-9_-]+/)?.[0];
    expect(link).toBeTruthy();
    const visitante = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor });
    try {
      await visitante.goto(new URL(link!).pathname);
      await expect(visitante.getByText(clienteEmail, { exact: true })).toHaveCount(0);
      await expect(visitante.getByRole("radio")).toHaveCount(0);
      await visitante.getByRole("button", { name: "Não quero mais receber" }).click();
      await expect(visitante.getByText("Você deixou de receber promoções por e-mail.")).toBeVisible();
      await expect(visitante.getByText("Avisos de compras, notas fiscais e boletos continuam sendo enviados normalmente.")).toBeVisible();
      await visitante.getByRole("radio", { name: "Recebo e-mails demais" }).check();
      await visitante.getByRole("button", { name: "Enviar resposta" }).click();
      await expect(visitante.getByText("Resposta enviada.")).toBeVisible();
      await verificaCaixaNaTela(visitante, ".mk-publico", { larguras: [1366, 1920] });
      await page.goto("/marketing/bloqueios");
      await page.getByRole("button", { name: "Descadastro (1)", exact: true }).click();
      await expect(page.getByRole("columnheader", { name: "Promoção" })).toBeAttached();
      await expect(page.getByRole("cell", { name: "Oferta E2E" })).toBeVisible();
    } finally {
      await visitante.close();
    }
  } finally {
    await page.close();
  }
});
