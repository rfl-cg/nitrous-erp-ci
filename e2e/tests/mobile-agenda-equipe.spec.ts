import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { entrar, SENHA } from "./helpers/empresa";
import { hoje, somarDias } from "./datas";
import { contextoDoPerfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// Agenda AG-08: agenda da equipe. O dono atribui uma tarefa a um colega pelo formulário; o colega a vê pendente na agenda dele, abre o
// convite, recusa (ou aceita e conclui); o dono é avisado no sino e vê a resposta. Roda no computador e em todos os perfis de toque (mobile-*.spec.ts).

const run = Date.now().toString(36);

test("agenda da equipe: atribuir a tarefa, o colega recusa e depois aceita e conclui", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const celular = toque && (info.project.use.viewport?.width ?? 1280) < 768;
  const minimo = toque ? 44 : 0;
  const sufixo = `${run}.${info.project.name}`;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "agenda", empresa: `Agenda Equipe E2E ${sufixo}`, nome: "Dono Agenda", base }, info);
  const lojas = await get("/lojas");
  const grupo = (await post("/grupos-acesso", { nome: "Equipe agenda", permissoes: ["agenda.ver", "agenda.editar"] })).id as string;
  const emailColega = `colega.agenda.${sufixo}@nitrous.test`;
  await post("/funcionarios", {
    nome: "Colega Agenda",
    email: emailColega,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });
  const titulo = `Conferir estoque ${run}`;

  // ---- O dono atribui a tarefa pelo formulário ----
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await fazerDepois(page);
  await page.goto("/agenda");
  await expect(page.getByRole("heading", { level: 1, name: "Minha agenda" })).toBeVisible();
  await page.getByTestId("agenda-visao-lista").click();
  await (celular ? page.getByTestId("agenda-fab") : page.getByTestId("agenda-novo")).click();
  await expect(page.getByTestId("agenda-form")).toBeVisible();
  await page.getByTestId("agenda-tipo-tarefa").click();
  await page.getByTestId("agenda-titulo").fill(titulo);
  await page.getByTestId("agenda-equipe-seletor").getByRole("button", { name: "Colega Agenda" }).click();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await page.getByTestId("agenda-salvar").click();
  await expect(page.getByTestId("agenda-form")).toBeHidden();

  // ---- O colega vê a tarefa pendente e recusa ----
  const ctx = await contextoDoPerfil(browser, info);
  try {
    const colega = await ctx.newPage();
    await entrar(colega, emailColega, { exato: true, aguardarSaida: true });
    await colega.goto("/agenda");
    await colega.getByTestId("agenda-visao-lista").click();
    const linha = colega.getByTestId("agenda-item").filter({ hasText: titulo });
    await expect(linha).toBeVisible();
    await expect(linha.getByTestId("agenda-pendente")).toBeVisible();
    await linha.click();
    await expect(colega.getByTestId("agenda-convite")).toBeVisible();
    await expect(colega.getByTestId("agenda-excluir")).toHaveCount(0); // só o dono apaga
    await expect(colega.getByTestId("agenda-editar")).toHaveCount(0);
    await semRolagemLateral(colega);
    await verificaLayout(colega, { minimo });
    await colega.getByTestId("agenda-recusar").click();
    await expect(linha).toHaveCount(0);

    // o dono é avisado e vê a recusa
    await expect
      .poll(async () => JSON.stringify(await get("/notificacoes?categoria=agenda")))
      .toContain("recusou a tarefa");
    const visao = await get(`/agenda?de=${hoje()}&ate=${somarDias(hoje(), 1)}&camadas=meus`);
    const item = (visao.itens as { titulo: string; id: string; participantes: { papel: string; resposta: string }[] }[]).find((i) => i.titulo === titulo);
    expect(item?.participantes.find((p) => p.papel === "atribuido")?.resposta).toBe("recusado");

    // ---- O colega aceita pelo sino/link e conclui ----
    await colega.goto(`/agenda?item=${item!.id}`);
    await expect(colega.getByTestId("agenda-convite")).toBeVisible();
    await colega.getByTestId("agenda-aceitar").click();
    await colega.goto(`/agenda?item=${item!.id}`);
    await expect(colega.getByTestId("agenda-detalhe")).toBeVisible();
    await colega.getByTestId("agenda-concluir").click();
    await colega.getByTestId("agenda-concluir").click(); // confirmar
    await expect(colega.getByTestId("agenda-detalhe")).toBeHidden();
    await expect
      .poll(async () => {
        const v = await get(`/agenda/itens/${item!.id}`);
        return v.concluido as boolean;
      })
      .toBeTruthy();
  } finally {
    await ctx.close();
  }
});
