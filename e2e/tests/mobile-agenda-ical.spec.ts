import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, verificaLayout } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { acaoDaAgenda } from "./helpers/agenda";

// AGE-01: Agenda › «Assinar no meu calendário». Gerar o link secreto (aparece uma vez), copiar, conferir o .ics por request (sem sessão),
// gerar um novo (o anterior para de valer) e revogar (corta na hora). Roda no computador e em todos os perfis de toque (mobile-*.spec.ts).

const run = Date.now().toString(36);

test("agenda: assinar no calendário, copiar o link, gerar outro e revogar", async ({ page, context }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = !!info.project.use.hasTouch;
  const largura = info.project.use.viewport?.width ?? 1280;
  const celular = largura < 768;
  const minimo = toque ? 44 : 0;
  await context.grantPermissions(["clipboard-read", "clipboard-write"]).catch(() => {});
  const email = emailUnico("agenda.ical", info);
  await cadastrarEmpresa(page, `Agenda iCal E2E ${info.project.name} ${run}`, email, { nome: "Admin iCal" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const amanha = new Date(Date.now() + 86_400_000).toISOString();
  const titulo = `Reunião, com vírgula ${run}`;
  const criar = await page.request.post("/v1/agenda/itens", { headers, data: { tipo: "compromisso", titulo, inicio: amanha } });
  expect(criar.ok(), await criar.text()).toBeTruthy();

  // O feed é público: a requisição vai SEM o token de sessão.
  const feed = async (url: string) => page.request.get(new URL(url).pathname);

  await page.goto("/agenda");
  await expect(page.getByRole("heading", { level: 1, name: "Minha agenda" })).toBeVisible();
  await (await acaoDaAgenda(page, "agenda-assinar")).click();
  await expect(page.getByTestId("agenda-ical")).toBeVisible();
  await page.getByTestId("agenda-ical-gerar").click();
  const campo = page.getByTestId("agenda-ical-url");
  await expect(campo).toBeVisible();
  const url1 = await campo.inputValue();
  expect(url1).toMatch(/\/v1\/agenda\/ical\/[0-9a-f]{64}\.ics$/);

  // Alvo de toque e layout com o modal aberto.
  const copiar = page.getByTestId("agenda-ical-copiar");
  conferirAlturaDeToque((await copiar.boundingBox())!.height);
  await verificaLayout(page, { minimo });
  if (celular) await expect(page.getByTestId("agenda-ical-webcal")).toHaveAttribute("href", /^webcal:\/\//);
  else if (!toque) await expect(page.getByTestId("agenda-ical-webcal")).toHaveCount(0);

  // Copiar.
  await copiar.click();
  await expect(page.getByText("Link copiado.")).toBeVisible();
  const copiado = await page.evaluate(() => navigator.clipboard.readText().catch(() => null));
  if (copiado !== null) expect(copiado).toBe(url1);

  // O .ics, sem sessão: o compromisso criado, os escapes e o cache.
  const r1 = await feed(url1);
  expect(r1.status()).toBe(200);
  expect(r1.headers()["content-type"]).toContain("text/calendar");
  expect(r1.headers()["cache-control"]).toBe("private, max-age=300");
  const ics = await r1.text();
  expect(ics).toContain("BEGIN:VCALENDAR");
  expect(ics).toContain(`SUMMARY:Reunião\\, com vírgula ${run}`);

  // Fechar e abrir de novo: o link ativo não é mostrado outra vez.
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("agenda-ical")).toBeHidden();
  await (await acaoDaAgenda(page, "agenda-assinar")).click();
  await expect(page.getByTestId("agenda-ical-ativo")).toBeVisible();
  await expect(page.getByTestId("agenda-ical-url")).toHaveCount(0);

  // Gerar um novo link revoga o anterior.
  await page.getByTestId("agenda-ical-novo").click();
  await page.getByRole("button", { name: "Gerar novo link" }).last().click();
  await expect(campo).toBeVisible();
  const url2 = await campo.inputValue();
  expect(url2).not.toBe(url1);
  expect((await feed(url1)).status()).toBe(404);
  expect((await feed(url2)).status()).toBe(200);

  // Revogar corta na hora.
  await page.getByTestId("agenda-ical-revogar").click();
  await expect(page.getByText("Link revogado.")).toBeVisible();
  await expect(page.getByTestId("agenda-ical-gerar")).toBeVisible();
  expect((await feed(url2)).status()).toBe(404);
});
