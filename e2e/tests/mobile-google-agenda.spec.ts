import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { conferirAlturaDeToque, verificaLayout, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { acaoDaAgenda } from "./helpers/agenda";

// CON-08: Google Agenda e Planilhas. Conectar a conta Google pela Agenda (autorização no Google falso montado em /v1/teste/email-oauth,
// NITROUS_EMAIL_OAUTH_FALSO=1), mandar a agenda ao calendário «Nitrous», ligar a planilha num relatório agendado e desligar.
// Nenhuma chamada real ao Google. O nome mobile-*.spec.ts liga os cinco perfis de toque.

test("Google Agenda: conectar, sincronizar, planilha do relatório agendado e desligar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = !!info.project.use.hasTouch;
  const minimo = toque ? 44 : 0;
  const api = await empresaPorApi(request, { prefixo: "google.agenda", empresa: "Google Agenda E2E", nome: "Operador Google", cnpj: "11222333000181", base }, info);

  // um compromisso para amanhã: o que a rotina leva ao Google (a janela da sincronização é relativa ao dia em que roda)
  // data-real: a janela da sincronização parte do relógio do servidor; só precisa cair dentro dela
  const amanha = new Date(Date.now() + 86_400_000).toISOString();
  await api.post("/agenda/itens", { tipo: "compromisso", titulo: "Reunião com fornecedor", inicio: amanha });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) sem conta ligada: o botão de conectar
  await page.goto("/agenda");
  await (await acaoDaAgenda(page, "agenda-google-abrir")).click();
  await expect(page.getByTestId("agenda-google")).toBeVisible();
  const conectar = page.getByTestId("agenda-google-conectar");
  await expect(conectar).toBeVisible();
  if (toque) conferirAlturaDeToque((await conectar.boundingBox())!.height);
  else expect((await conectar.boundingBox())!.height).toBeGreaterThanOrEqual(30);
  await verificaLayout(page, { minimo });
  await conectar.click();

  // 2) a volta da autorização é a Agenda (a conta é da pessoa: quem não administra integrações não passa pela Central); conta ligada
  await expect(page).toHaveURL(/\/agenda/);
  await expect(page.getByText("Conta conectada.")).toBeVisible();

  // 3) o painel do Google abre sozinho com a conta e as escolhas; sincronizar leva o compromisso ao Google
  await expect(page.getByTestId("agenda-google-conta")).toContainText("loja@nitrous.test");
  await expect(page.getByRole("switch", { name: "Mostrar a minha agenda no Google" })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByRole("switch", { name: "Importar horários ocupados no Google" })).toHaveAttribute("aria-checked", "true");
  const sincronizar = page.getByTestId("agenda-google-sincronizar");
  if (toque) conferirAlturaDeToque((await sincronizar.boundingBox())!.height);
  else expect((await sincronizar.boundingBox())!.height).toBeGreaterThanOrEqual(minimo);
  await sincronizar.click();
  await expect(page.getByText("Sincronizado com o Google.")).toBeVisible();
  await expect(page.getByTestId("agenda-google-resumo")).toContainText("1 no calendário do Google");
  await expect(page.getByTestId("agenda-google-resumo")).not.toContainText("ainda não sincronizou");
  await verificaLayout(page, { minimo });
  if (toque) await semRolagemLateral(page);
  // desligar o envio da agenda é escolha da pessoa
  await page.getByRole("switch", { name: "Mostrar a minha agenda no Google" }).click();
  await expect(page.getByRole("switch", { name: "Mostrar a minha agenda no Google" })).toHaveAttribute("aria-checked", "false");
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("agenda-google")).toBeHidden();

  // 4) o relatório agendado ganha a opção da planilha
  await page.goto("/relatorios/cadastros/clientes");
  await page.getByTestId("rel-agendar").click();
  await expect(page.getByTestId("agendar-envio")).toBeVisible();
  await page.getByTestId("agendar-nome").fill("Clientes na planilha");
  await page.getByTestId(`agendar-dest-${api.email}`).check();
  const planilha = page.getByTestId("agendar-planilha-google");
  await expect(planilha).toContainText("loja@nitrous.test");
  await planilha.getByRole("switch").click();
  await expect(planilha.getByRole("switch")).toHaveAttribute("aria-checked", "true");
  if (toque) await semRolagemLateral(page);
  await page.getByTestId("agendar-salvar").click();
  await expect(page.getByText("Envio agendado")).toBeVisible();
  const lista = (await api.get("/relatorios-agendados")) as { items: { id: string; nome: string }[] };
  const itens = lista.items;
  const ag = itens.find((x) => x.nome === "Clientes na planilha");
  expect(ag).toBeTruthy();
  expect((await api.get(`/relatorios-agendados/${ag!.id}/planilha-google`)).ativo).toBe(true);

  // 5) desligar o Google
  await page.goto("/agenda");
  await (await acaoDaAgenda(page, "agenda-google-abrir")).click();
  await page.getByTestId("agenda-google-desligar").click();
  await page.getByRole("button", { name: "Desativar" }).last().click();
  await expect(page.getByText(/Google desativado/)).toBeVisible();
  await expect(page.getByTestId("agenda-google-conectar")).toBeVisible();
  expect((await api.get("/google")).conectado).toBe(false);
});
