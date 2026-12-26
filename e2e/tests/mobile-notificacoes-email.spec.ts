import { entrar, emailUnico } from "./helpers/empresa";
import { base, cruzaMinimo, empresa, esperaAvisos } from "./helpers/notificacoes";
import { emailsPara, textoDoEmail } from "./helpers/mailpit";
import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, semRolagemLateralTolerante } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// NOT-04: entrega dos avisos do sino por e-mail, por pessoa. Padrão «nunca»; «na hora» chega pelo job de e-mail (um tick por minuto);
// «Tudo no resumo diário» marca todos os avisos. A tela funciona em qualquer largura (a decisão usa isMobile e a janela, nunca o nome do perfil).


test("preferências: e-mail por aviso, tudo no resumo diário e envio na hora no Mailpit", async ({ page, request, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("sino.mail", info);
  const c = await empresa(request, "Sino Email E2E", email);
  await entrar(page, email, { exato: true, titulo: "Dona" });
  const largura = page.viewportSize()!.width;

  await page.goto("/notificacoes/preferencias");
  await expect(page.getByRole("heading", { level: 1, name: "Preferências de notificações" })).toBeVisible();
  await expect(page.getByText("Em breve")).toHaveCount(0);
  // PERM-13b: o aviso de aprovação por WhatsApp nasce desligado
  await expect(page.getByTestId("pref-zap-aprovacao_pedida").getByRole("switch")).toHaveAttribute("aria-checked", "false");
  // APROV-01: sem canal de WhatsApp ligado, a chave fica indisponível e diz o motivo
  await expect(page.getByTestId("pref-zap-aprovacao_pedida").getByRole("switch")).toBeDisabled();
  await expect(page.getByTestId("pref-zap-sem-canal-aprovacao_pedida")).toBeVisible();
  const minimo = page.getByTestId("pref-email-estoque_minimo");
  await expect(minimo).toHaveValue("nunca"); // padrão: nenhum e-mail sem a pessoa ligar
  await semRolagemLateralTolerante(page);
  if (isMobile || largura < 1024) {
    conferirAlturaDeToque((await minimo.boundingBox())!.height);
    expect(await minimo.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
  }
  const caixa = (await minimo.boundingBox())!;
  expect(caixa.x + caixa.width).toBeLessThanOrEqual(largura + 1);

  // «Tudo no resumo diário» marca todos; salvar grava
  await page.getByTestId("pref-tudo-resumo").click();
  await expect(minimo).toHaveValue("resumo");
  await expect(page.getByTestId("pref-email-nota_rejeitada")).toHaveValue("resumo");
  await page.getByTestId("pref-salvar").click();
  await expect(page.getByText("Preferências salvas.")).toBeVisible();
  const lerAvisos = async () => (await (await request.get(base + "/v1/notificacoes/preferencias", { headers: c.h })).json()).avisos as { chave: string; email: string }[];
  expect((await lerAvisos()).every((a) => a.email === "resumo")).toBeTruthy();

  // um aviso na hora
  await minimo.selectOption("na_hora");
  const salvo = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/notificacoes/preferencias" && r.request().method() === "PUT");
  await page.getByTestId("pref-salvar").click();
  expect((await salvo).ok()).toBeTruthy();
  // o aviso do primeiro «Salvar» ainda pode estar na tela: confere o mais novo
  await expect(page.getByText("Preferências salvas.").last()).toBeVisible();
  expect((await lerAvisos()).find((a) => a.chave === "estoque_minimo")?.email).toBe("na_hora");
  await semRolagemLateralTolerante(page);

  // o aviso real chega ao sino e, na hora, ao Mailpit (uma vez só)
  await cruzaMinimo(c, "Esponja do Sino por E-mail");
  await esperaAvisos(c, 1);
  let id = "";
  await expect
    .poll(async () => {
      id = (await emailsPara(request, email)).find((m) => m.Subject.includes("Abaixo do mínimo"))?.ID ?? "";
      return id;
    }, { timeout: 150_000, intervals: [2_000, 5_000] })
    .not.toBe("");
  expect(await textoDoEmail(request, id)).toContain("Esponja do Sino por E-mail");
  await page.waitForTimeout(3_000);
  expect((await emailsPara(request, email)).filter((m) => m.Subject.includes("Abaixo do mínimo"))).toHaveLength(1);

  // «Nenhum por e-mail» volta ao padrão
  await page.getByTestId("pref-nenhum-email").click();
  await expect(minimo).toHaveValue("nunca");
});
