import { createHash } from "node:crypto";
import { expect, test } from "@playwright/test";
import { criarContaConfirmada } from "./helpers/confirmacao-email";
import { aplicarTema } from "./helpers/layout";
import { SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { assentar, semEsqueleto } from "./helpers/esperas";

test("fotos 360", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const ctx = await browser.newContext({ baseURL: info.project.use.baseURL, viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce", locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
  const p = await ctx.newPage();
  const fotos: Record<string, [string, Buffer][]> = { light: [], dark: [] };
  const foto = async (nome: string) => {
    await assentar(p);
    await semEsqueleto(p);
    await expect(p.locator(".cfg-spin, [aria-busy=true]")).toHaveCount(0);
    for (const tema of ["dark", "light"]) {
      await aplicarTema(p, tema);
      fotos[tema].push([nome, await p.screenshot({ animations: "disabled" })]);
    }
  };
  const titulo = (t: string | RegExp) => expect(p.getByRole("heading", { level: 1, name: t })).toBeVisible();
  const clicar = (id: string) => p.getByTestId(id).click();

  await p.goto("/cadastro");
  await p.getByLabel("Nome da empresa").fill("Aurora Fotos");
  await p.getByLabel("Seu nome").fill("Marina Fotos");
  await p.getByLabel("E-mail").fill(`fotos.360.${info.project.name}.${Date.now()}@nitrous.test`);
  await p.getByLabel("Senha").fill(SENHA);
  await criarContaConfirmada(p);
  await titulo(/^Olá, Marina/); await foto("1 ola");
  await clicar("cfg-continuar");
  await p.getByTestId("cfg-empresa").fill("Aurora Mudada");
  await foto("2 cnpj");
  await clicar("cfg-pular");
  await expect(p.getByRole("dialog")).toBeVisible(); await foto("pergunta");
  await p.getByRole("dialog").getByRole("button", { name: "Sair sem salvar" }).click();
  await expect(p.getByTestId("cfg-seg-varejo")).toBeVisible(); await foto("3 segmento");
  await p.goto("/configurar?passo=notas");
  await titulo("Vamos emitir notas?");
  await p.getByTestId("cfg-config-fiscal").scrollIntoViewIfNeeded();
  await foto("8 notas (link)");
  await p.goto("/configurar?passo=equipe");
  await titulo("Quem trabalha com você?"); await foto("9 equipe");
  await p.goto("/configurar?passo=tour");
  await titulo("Quatro coisas que fazem diferença"); await foto("13 tour");

  const folha = await ctx.browser()!.newPage({ viewport: { width: 4 * 368 + 8, height: 600 } });
  for (const tema of ["light", "dark"]) {
    await folha.setContent(`<body style="margin:0;padding:4px;background:#e11;display:flex;flex-wrap:wrap;gap:8px;font:14px sans-serif">${fotos[tema].map(([n, b]) => `<figure style="margin:0;width:360px;background:#fff"><figcaption>${n}</figcaption><img style="width:100%;display:block" src="data:image/png;base64,${b.toString("base64")}"></figure>`).join("")}</body>`);
    const imagem = await folha.screenshot({ fullPage: true });
    console.log(`FOLHA 360 ${tema} ${createHash("sha1").update(imagem).digest("hex")}`);
    await info.attach(`folha-360-${tema}`, { body: imagem, contentType: "image/png" });
  }
  await folha.close();
  await ctx.close();
  expect(0, "falha de propósito: só assim o relatório com as fotos é enviado").toBe(1);
});
