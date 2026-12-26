import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { hoje as hojeBR, somarDias } from "./datas";
import { TEMPO } from "./helpers/tempos";

// Agenda AG-07: recorrência. Cria um compromisso que se repete («Todo dia», 4 vezes), pergunta «Só este / Este e os próximos / Todos» ao
// excluir e ao editar, e confere as ocorrências pela API. Roda no computador e em todos os perfis de toque (mobile-*.spec.ts).

const run = Date.now().toString(36);

type Oc = { id: string; titulo: string; dia: string; ocorrencia: string; repetir: string };

test("agenda: repetir, excluir só uma data e editar esta e as próximas", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const celular = toque && (info.project.use.viewport?.width ?? 1280) < 768;
  const minimo = toque ? 44 : 0;
  const email = emailUnico("agenda.rec", info);
  await cadastrarEmpresa(page, `Agenda Rec E2E ${info.project.name} ${run}`, email, { nome: "Admin Agenda" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const hoje = hojeBR();
  const titulo = `Ronda ${run}`;
  const lista = async () => {
    const r = await page.request.get(`/v1/agenda?de=${hoje}&ate=${somarDias(hoje, 10)}&camadas=meus`, { headers });
    return ((await r.json()).itens as Oc[]).filter((i) => i.titulo.includes(`${run}`));
  };

  await page.goto("/agenda");
  await expect(page.getByRole("heading", { level: 1, name: "Minha agenda" })).toBeVisible();
  await page.getByTestId("agenda-visao-lista").click(); // a lista não depende do dia da semana de hoje

  // ---- Criar com repetição ----
  await (celular ? page.getByTestId("agenda-fab") : page.getByTestId("agenda-novo")).click();
  await expect(page.getByTestId("agenda-form")).toBeVisible();
  await page.getByTestId("agenda-titulo").fill(titulo);
  await page.getByTestId("agenda-hora").fill("23:30");
  await page.getByTestId("agenda-repetir-DAILY").click();
  await expect(page.getByTestId("agenda-repetir-opcoes")).toBeVisible();
  // UX-21: apagar o «1» do «A cada» e digitar «3» dá «3» (antes o campo voltava a 1 na hora e ficava «13»); depois volta a 1
  const intervalo = page.getByTestId("agenda-repetir-intervalo");
  await expect(intervalo).toHaveValue("1");
  await intervalo.click();
  await intervalo.press("End");
  await intervalo.press("Backspace");
  await expect(intervalo).toHaveValue("");
  await intervalo.pressSequentially("3");
  await expect(intervalo).toHaveValue("3");
  await intervalo.press("Backspace");
  await intervalo.pressSequentially("1");
  await expect(intervalo).toHaveValue("1");
  await page.getByTestId("agenda-repetir-fim-vezes").click();
  await page.getByTestId("agenda-repetir-vezes").fill("4");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await page.getByTestId("agenda-salvar").click();
  await expect(page.getByTestId("agenda-form")).toBeHidden();
  await expect.poll(async () => (await lista()).length).toBe(4);
  let oc = await lista();
  expect(new Set(oc.map((o) => o.id)).size).toBe(1); // uma linha só, quatro ocorrências
  expect(oc.map((o) => o.ocorrencia)).toEqual([0, 1, 2, 3].map((n) => somarDias(hoje, n)));
  expect(oc[0]!.repetir).toBe("FREQ=DAILY;COUNT=4");

  // ---- Excluir só a de hoje ----
  await page.getByTestId("agenda-item").filter({ hasText: titulo }).first().click();
  await expect(page.getByTestId("agenda-detalhe-repete")).toContainText("Todo dia");
  await page.getByTestId("agenda-excluir").click();
  await expect(page.getByTestId("agenda-escopo")).toBeVisible();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await page.getByTestId("agenda-escopo-so_esta").check();
  await page.getByTestId("agenda-escopo-confirmar").click();
  await expect.poll(async () => (await lista()).length).toBe(3);
  oc = await lista();
  expect(oc.map((o) => o.ocorrencia)).toEqual([1, 2, 3].map((n) => somarDias(hoje, n)));

  // ---- Editar esta e as próximas: divide a série a partir do segundo dia ----
  await page.getByTestId("agenda-item").filter({ hasText: titulo }).first().click();
  await page.getByTestId("agenda-editar").click();
  await expect(page.getByTestId("agenda-form")).toBeVisible();
  await page.getByTestId("agenda-titulo").fill(`${titulo} nova`);
  await page.getByTestId("agenda-salvar").click();
  await expect(page.getByTestId("agenda-escopo")).toBeVisible();
  await page.getByTestId("agenda-escopo-esta_e_proximas").check();
  await page.getByTestId("agenda-escopo-confirmar").click();
  await expect(page.getByTestId("agenda-form")).toBeHidden();
  await expect
    .poll(async () => (await lista()).map((o) => `${o.ocorrencia}:${o.titulo.endsWith("nova")}`).join(" "))
    .toBe([1, 2, 3].map((n) => `${somarDias(hoje, n)}:true`).join(" "));
  oc = await lista();
  expect(new Set(oc.map((o) => o.id)).size).toBe(1); // a série nova (a mãe só tem a data já excluída)
  expect(oc[0]!.repetir).toBe("FREQ=DAILY;COUNT=3");
  await semRolagemLateral(page);
});
