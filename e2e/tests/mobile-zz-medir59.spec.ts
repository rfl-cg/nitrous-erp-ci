// TEMPORÁRIO (não entra no repositório): mede o Painel no celular e o Orçamento de despesas em 1366, e reprova de propósito para publicar.
import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { assentar } from "./helpers/esperas";
import { TEMPO } from "./helpers/tempos";

test("medidas da revisão", async ({ browser }, info) => {
  test.setTimeout(TEMPO.outro(300_000));
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  await cadastrarEmpresa(page, "Medidas Lume", emailsUnicos("medir59", info)("admin"), { nome: "Admin Medidas" });
  const desktop = !info.project.use.hasTouch;
  if (desktop) await page.setViewportSize({ width: 1366, height: 768 });
  const medidas: string[] = [];
  const medir = (nome: string, seletores: string) =>
    page.evaluate((s) => [...document.querySelectorAll<HTMLElement>(s)].slice(0, 9).map((e) => { const r = e.getBoundingClientRect(); return `${(e.textContent ?? "").trim().slice(0, 14)} @${r.x.toFixed(0)},${r.y.toFixed(0)} ${r.width.toFixed(0)}x${r.height.toFixed(0)}${e.scrollWidth > e.clientWidth + 1 ? ` sw${e.scrollWidth}` : ""}`; }).join(" | "), seletores).then((t) => medidas.push(`${nome}: ${t}`));
  const foto = async (nome: string) => info.attach(nome, { body: await page.screenshot(), contentType: "image/png" });

  await page.goto("/");
  await expect(page.locator(".painel .pn-layoutbar").first()).toBeVisible();
  await assentar(page);
  await medir("painel-barras", ".painel .pn-head, .painel .pn-page-actions, .painel .pn-layoutbar");
  await medir("painel-botoes", ".painel .pn-layoutbar .btn, .painel .pn-page-actions .btn");
  await foto("painel");

  await page.goto("/financeiro/orcamento");
  await expect(page.locator(".orc-linha").nth(2)).toBeVisible();
  await assentar(page);
  medidas.push(`orc-pagina: ${await page.evaluate(() => `altura ${document.documentElement.scrollHeight} grade-direita ${document.querySelector(".orc-grade")!.getBoundingClientRect().right.toFixed(0)}`)}`);
  await medir("orc-linhas", ".orc-linha:nth-of-type(-n+4)");
  await medir("orc-botoes", ".orc-acao .btn");
  await medir("orc-meses", ".orc-mes input");
  await foto("orcamento");
  expect(medidas).toEqual([]);
});
