import { expect, test, type Page } from "@playwright/test";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { verificaCaixaNaTela } from "./helpers/layout";
import { SENHA } from "./helpers/empresa";
import { ehCelular, irPara } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

test("consentimento, WhatsApp, etiquetas, público e bloqueios", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const opcoes = { baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" as const };
  const page = await browser.newPage(opcoes);
  const visitante = await browser.newPage(opcoes);
  page.setDefaultTimeout(25_000);
  visitante.setDefaultTimeout(25_000);
  async function conferirTamanhos(tela: Page, seletor: string) {
    await verificaCaixaNaTela(tela, seletor, { alvos: "button, a.btn, summary", esquerda: true, primeiro: true });
    if (!hasTouch) {
      const original = tela.viewportSize()!;
      await tela.setViewportSize({ width: 1920, height: 1080 });
      await verificaCaixaNaTela(tela, seletor, { alvos: "button, a.btn, summary", esquerda: true, primeiro: true });
      await tela.setViewportSize(original);
    }
  }
  const sufixo = `${Date.now()}-${info.project.name}`;
  const email = `mk-admin-${sufixo}@nitrous.test`;
  const clienteEmail = `mk-cliente-${sufixo}@nitrous.test`;
  try {
    if (!hasTouch) {
      await page.setViewportSize({ width: 1366, height: 900 });
      await visitante.setViewportSize({ width: 1366, height: 900 });
    }
    const conta = await cadastrarConfirmado(page.request, "/v1/auth/cadastro?modo=cookie", {
      data: { empresa: "Marketing E2E", nome: "Admin Marketing", email, senha: SENHA },
    });
    expect(conta.ok(), await conta.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await conta.json()).access_token}` };
    const primeiroAcesso = await page.request.post("/v1/primeiro-acesso/encerrar", { headers, data: { acao: "dispensar" } });
    expect(primeiroAcesso.ok(), await primeiroAcesso.text()).toBeTruthy();
    const criado = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: "Cliente Marketing", email: clienteEmail, celular: "(71) 99999-0000" } });
    expect(criado.ok(), await criado.text()).toBeTruthy();
    const id = (await criado.json()).id;
    await page.goto(`/cadastros/clientes/${id}/editar`);
    const chave = page.getByRole("switch", { name: "Aceita receber promoções por e-mail" });
    await expect(chave).toBeVisible();
    await expect(chave).not.toBeChecked();
    await conferirTamanhos(page, ".mk-panel");
    await page.getByRole("button", { name: "Pedir autorização pelo WhatsApp" }).click();
    const wa = new URL((await page.getByRole("link", { name: "Abrir mensagem no WhatsApp" }).getAttribute("href"))!);
    expect(wa.hostname).toBe("wa.me");
    const link = wa.searchParams.get("text")?.match(/https?:\/\/\S+/)?.[0];
    expect(link).toBeTruthy();
    await visitante.goto(link!);
    await expect(visitante.getByText("Marketing E2E")).toBeVisible();
    await expect(visitante.getByText(clienteEmail, { exact: true })).toHaveCount(0);
    await conferirTamanhos(visitante, ".mk-publico");
    await visitante.getByRole("button", { name: "Quero receber promoções" }).click();
    await expect(visitante.getByRole("status")).toContainText("Você aceitou");
    await page.reload();
    await expect(chave).toBeChecked();
    await page.getByText("Histórico de consentimento").click();
    await expect(page.getByText(/Concedido · Link público/)).toBeVisible();

    await page.getByText("Gerenciar etiquetas").click();
    await page.getByLabel("Nome da etiqueta").fill("VIP");
    await page.getByRole("button", { name: "Criar etiqueta" }).click();
    await page.getByRole("combobox", { name: "Vincular etiqueta" }).selectOption({ label: "VIP" });
    await expect(page.getByRole("button", { name: "Remover etiqueta VIP" })).toBeVisible();
    await page.goto("/cadastros/clientes");
    // CEL-04: no celular os filtros abrem pelo botão ao lado da busca
    await page.getByRole("button", { name: "Mais filtros" }).or(page.getByTestId("lista-celular").getByRole("button", { name: /^Filtros/ })).click();
    await page.getByRole("combobox", { name: "Etiqueta", exact: true }).selectOption({ label: "VIP" });
    await page.getByRole("button", { name: "Aplicar filtros" }).click();
    await expect(page.getByText("Cliente Marketing", { exact: true }).first()).toBeVisible();

    const gaveta = page.getByRole("button", { name: "Abrir menu" });
    if (await ehCelular(page)) {
      await irPara(page, true, "Marketing", "Promoções por e-mail");
    } else if (await gaveta.isVisible()) {
      await gaveta.click();
      const menu = page.locator("#gaveta");
      await menu.getByRole("button", { name: "Marketing", exact: true }).click();
      await menu.getByRole("link", { name: "Promoções por e-mail" }).click();
    } else {
      const botao = page.getByRole("button", { name: "Marketing", exact: true });
      if (hasTouch) await botao.click(); else await botao.hover();
      await page.getByRole("menuitem", { name: "Promoções por e-mail" }).click();
    }
    await expect(page.getByRole("button", { name: "Ver os 1 destinatários" })).toBeVisible();
    await page.getByRole("combobox", { name: "Tipo de condição" }).selectOption("etiqueta");
    await page.getByRole("button", { name: "Adicionar condição" }).click();
    await page.getByRole("combobox", { name: "Etiqueta", exact: true }).selectOption({ label: "VIP" });
    await page.getByRole("button", { name: "Ver os 1 destinatários" }).click();
    await expect(page.getByRole("listitem").filter({ hasText: clienteEmail })).toBeVisible();
    await page.getByLabel("Nome do público").fill("Clientes VIP");
    await page.getByRole("button", { name: "Salvar como público" }).click();
    await expect(page.getByRole("combobox", { name: "Carregar público salvo" }).locator("option", { hasText: "Clientes VIP" })).toBeAttached();
    await conferirTamanhos(page, (await ehCelular(page)) ? ".cel-tela" : ".mk-page");

    await page.goto("/marketing/bloqueios");
    // CEL-16B: no celular o bloqueio abre numa folha, pelo botão do alto
    const celular = await ehCelular(page);
    if (celular) await page.getByRole("button", { name: "Bloquear e-mails" }).click();
    await page.getByLabel("E-mails a bloquear").fill(clienteEmail);
    await (celular ? page.getByRole("dialog", { name: "Bloquear e-mails" }) : page).getByRole("button", { name: "Bloquear e-mails" }).click();
    await expect(page.getByText(clienteEmail, { exact: true })).toBeVisible();
    await conferirTamanhos(page, celular ? ".cel-tela" : ".mk-page");
    await page.goto(`/cadastros/clientes/${id}/editar`);
    await expect(page.getByText("Este e-mail está bloqueado e não recebe promoções.")).toBeVisible();
    await chave.click();
    await expect(page.getByRole("button", { name: "Revogar consentimento" })).toBeVisible();
    await page.goto("/marketing/promocoes");
    await expect(page.getByText("1 bloqueado · 0 duplicados")).toBeVisible();
    await expect(page.getByRole("button", { name: /destinatários/ })).toHaveCount(0);
  } finally {
    await visitante.close();
    await page.close();
  }
});
