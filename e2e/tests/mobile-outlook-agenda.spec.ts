import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { conferirAlturaDeToque, verificaLayout, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { acaoDaAgenda } from "./helpers/agenda";

// CRM-G14: Outlook Agenda, no mesmo motor do Google Agenda (CON-08). Conectar a conta Microsoft pela Agenda (autorização na Microsoft falsa
// montada em /v1/teste/email-oauth, NITROUS_EMAIL_OAUTH_FALSO=1), mandar a agenda ao calendário «Nitrous» e desligar. Uma pessoa liga um
// calendário por vez: com o Outlook ligado, o painel do Google avisa e não oferece conectar. Nenhuma chamada real à Microsoft. O nome
// mobile-*.spec.ts liga os cinco perfis de toque.

test("Outlook Agenda: conectar, sincronizar, um calendário por vez e desligar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = !!info.project.use.hasTouch;
  const minimo = toque ? 44 : 0;
  const api = await empresaPorApi(request, { prefixo: "outlook.agenda", empresa: "Outlook Agenda E2E", nome: "Operador Outlook", cnpj: "11222333000181", base }, info);

  // um compromisso para amanhã: o que a rotina leva ao Outlook (a janela da sincronização é relativa ao dia em que roda)
  // data-real: a janela da sincronização parte do relógio do servidor; só precisa cair dentro dela
  const amanha = new Date(Date.now() + 86_400_000).toISOString();
  await api.post("/agenda/itens", { tipo: "compromisso", titulo: "Reunião com fornecedor", inicio: amanha });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) sem conta ligada: o botão de conectar o Outlook
  await page.goto("/agenda");
  const abrir = await acaoDaAgenda(page, "agenda-outlook-abrir");
  if (toque) conferirAlturaDeToque((await abrir.boundingBox())!.height);
  await abrir.click();
  await expect(page.getByTestId("agenda-outlook")).toBeVisible();
  const conectar = page.getByTestId("agenda-outlook-conectar");
  await expect(conectar).toBeVisible();
  const alturaConectar = (await conectar.boundingBox())!.height;
  if (toque) conferirAlturaDeToque(alturaConectar);
  else expect(alturaConectar).toBeGreaterThanOrEqual(30);
  await verificaLayout(page, { minimo });
  await conectar.click();

  // 2) a volta da autorização é a Agenda (a conta é da pessoa: quem não administra integrações não passa pela Central); conta ligada
  await expect(page).toHaveURL(/\/agenda/);
  await expect(page.getByText("Conta conectada.")).toBeVisible();

  // 3) o painel do Outlook abre sozinho com a conta e as escolhas; sincronizar leva o compromisso ao Outlook
  await expect(page.getByTestId("agenda-outlook-conta")).toContainText("loja@nitrous.test");
  await expect(page.getByRole("switch", { name: "Mostrar a minha agenda no Outlook" })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByRole("switch", { name: "Importar horários ocupados no Outlook" })).toHaveAttribute("aria-checked", "true");
  const sincronizar = page.getByTestId("agenda-outlook-sincronizar");
  if (toque) conferirAlturaDeToque((await sincronizar.boundingBox())!.height);
  else expect((await sincronizar.boundingBox())!.height).toBeGreaterThanOrEqual(minimo);
  await sincronizar.click();
  await expect(page.getByText("Sincronizado com o Outlook.")).toBeVisible();
  await expect(page.getByTestId("agenda-outlook-resumo")).toContainText("1 no calendário do Outlook");
  await expect(page.getByTestId("agenda-outlook-resumo")).not.toContainText("ainda não sincronizou");
  await verificaLayout(page, { minimo });
  if (toque) await semRolagemLateral(page);
  const status = await api.get("/google");
  expect(status.provedor).toBe("microsoft");
  expect(status.eventos).toBe(1);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("agenda-outlook")).toBeHidden();

  // 4) um calendário por vez: o painel do Google avisa e não oferece conectar
  await (await acaoDaAgenda(page, "agenda-google-abrir")).click();
  await expect(page.getByTestId("agenda-google-outro")).toContainText("Você já ativou o Outlook");
  await expect(page.getByTestId("agenda-google-conectar")).toHaveCount(0);
  if (toque) await semRolagemLateral(page);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("agenda-google")).toBeHidden();

  // 5) desligar o Outlook
  await (await acaoDaAgenda(page, "agenda-outlook-abrir")).click();
  await page.getByTestId("agenda-outlook-desligar").click();
  await page.getByRole("button", { name: "Desativar" }).last().click();
  await expect(page.getByText(/Outlook desativado/)).toBeVisible();
  await expect(page.getByTestId("agenda-outlook-conectar")).toBeVisible();
  expect((await api.get("/google")).conectado).toBe(false);
});
