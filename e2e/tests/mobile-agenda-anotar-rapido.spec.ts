import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { hoje as hojeBR, somarDias } from "./datas";
import { TEMPO } from "./helpers/tempos";

// Agenda AG-10: «Anotar rápido». O texto livre vira um RASCUNHO (formulário já preenchido); nada é salvo até o toque em «Salvar».
// Também liga «Sua agenda de hoje» por e-mail nas configurações. Roda no computador e em todos os perfis de toque (mobile-*.spec.ts).

const run = Date.now().toString(36);

type It = { id: string; titulo: string; tipo: string; pessoa_id: string | null; inicio: string };

test("agenda: anotar rápido vira rascunho e só salva no toque", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const minimo = toque ? 44 : 0;
  const email = emailUnico("agenda.anotar", info);
  await cadastrarEmpresa(page, `Agenda Anotar E2E ${info.project.name} ${run}`, email, { nome: "Admin Agenda" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const nome = `Marina ${run}`;
  const nome2 = `Joana ${run}`;
  for (const n of [nome, `${nome2} Lima`, `${nome2} Prado`, `Felipe ${run}`]) {
    expect((await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: n } })).status()).toBe(201);
  }
  const itens = async () => {
    const hoje = hojeBR();
    const fim = somarDias(hojeBR(), 40);
    const r = await page.request.get(`/v1/agenda?de=${hoje}&ate=${fim}&camadas=meus`, { headers });
    return ((await r.json()).itens as It[]).filter((i) => i.titulo.includes(run));
  };

  await page.goto("/agenda");
  await expect(page.getByRole("heading", { level: 1, name: "Minha agenda" })).toBeVisible();
  const campo = page.getByTestId("agenda-anotar-texto");
  await expect(campo).toBeVisible();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  // ---- Um cliente só: o formulário abre preenchido e nada foi salvo ----
  await campo.fill(`reunião sexta 15h com ${nome}`);
  await page.getByTestId("agenda-anotar-ir").click();
  await expect(page.getByTestId("agenda-form")).toBeVisible();
  await expect(page.getByTestId("agenda-titulo")).toHaveValue(`Reunião com ${nome}`);
  await expect(page.getByTestId("agenda-hora")).toHaveValue("15:00");
  await semRolagemLateral(page);
  expect(await itens()).toHaveLength(0); // rascunho: nada gravado ainda
  await page.getByTestId("agenda-salvar").click();
  await expect(page.getByTestId("agenda-form")).toBeHidden();
  await expect.poll(async () => (await itens()).length).toBe(1);
  const salvo = (await itens())[0]!;
  expect(salvo.tipo).toBe("compromisso");
  // a API devolve o instante em UTC («…T18:00:00Z»); o compromisso é às 15h de Brasília
  expect(new Date(salvo.inicio).toLocaleTimeString("pt-BR", { timeZone: "America/Sao_Paulo", hour: "2-digit", minute: "2-digit" })).toBe("15:00");

  // ---- Nome repetido: a pessoa escolhe o cliente antes de abrir ----
  await campo.fill(`retorno com ${nome2} amanhã 9h`);
  await page.getByTestId("agenda-anotar-ir").click();
  await expect(page.getByTestId("agenda-anotar-clientes")).toBeVisible();
  expect(await page.getByTestId("agenda-anotar-cliente").count()).toBe(2);
  await verificaLayout(page, { minimo });
  await page.getByTestId("agenda-anotar-cliente").filter({ hasText: "Prado" }).click();
  await expect(page.getByTestId("agenda-form")).toBeVisible();
  await expect(page.getByTestId("agenda-titulo")).toHaveValue(`Retorno com ${nome2}`);
  expect(await itens()).toHaveLength(1); // ainda só o primeiro
  await page.keyboard.press("Escape");
  await page.getByTestId("agenda-form").waitFor({ state: "hidden" }).catch(() => {});

  // ---- Um cliente só parecido (pelo som): pergunta antes, não vincula sozinho ----
  await campo.fill(`reunião sexta 16h com Phelipe ${run}`);
  await page.getByTestId("agenda-anotar-ir").click();
  const parecido = page.getByTestId("agenda-anotar-clientes");
  await expect(parecido).toContainText("É este?");
  await expect(parecido.getByTestId("agenda-anotar-cliente")).toHaveText(new RegExp(`Felipe ${run}`));
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await parecido.getByRole("button", { name: "Não é este" }).click();
  await expect(page.getByTestId("agenda-form")).toBeVisible();
  await page.keyboard.press("Escape");
  await page.getByTestId("agenda-form").waitFor({ state: "hidden" }).catch(() => {});

  // ---- Configurações: «Sua agenda de hoje» por e-mail ----
  await page.goto("/agenda/configuracoes");
  await expect(page.getByTestId("agenda-prefs-resumo")).toBeVisible();
  await page.getByRole("switch", { name: "Receber Sua agenda de hoje por e-mail" }).click();
  await expect(page.getByTestId("agenda-prefs-resumo-hora")).toHaveValue("8");
  await page.getByTestId("agenda-prefs-resumo-hora").selectOption("9");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await page.getByTestId("agenda-prefs-salvar").click();
  await expect.poll(async () => {
    const r = await page.request.get("/v1/agenda/preferencias", { headers });
    const p = await r.json();
    return `${p.resumo_email}:${p.resumo_hora}`;
  }).toBe("true:9");
});
